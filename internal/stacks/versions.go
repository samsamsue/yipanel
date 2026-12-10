package stacks

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

const versionCacheTTL = 24 * time.Hour

// VersionCatalog holds available versions per component type with cache metadata.
type VersionCatalog struct {
	Versions  map[string][]string `json:"versions"`
	Source    string              `json:"source"`     // "dockerhub" | "registry-mirror" | "official-images" | "builtin"
	UpdatedAt int64               `json:"updated_at"` // unix seconds; 0 if builtin only
	TTLHours  int                 `json:"ttl_hours"`
}

// DefaultComponentVersions returns a curated wide version list available offline with 0ms latency.
// All entries here are guaranteed to be preserved (never truncated by newer innovation releases).
func DefaultComponentVersions() map[string][]string {
	return map[string][]string{
		"php":      {"8.5", "8.4", "8.3", "8.2", "8.1", "8.0", "7.4"},
		"mysql":    {"8.4", "8.0", "5.7"},
		"redis":    {"8.4", "8.0", "7.4", "7.2", "6.2"},
		"mongodb":  {"8.0", "7.0", "6.0", "5.0"},
		"postgres": {"18", "17", "16", "15", "14", "13"},
		"nodejs":   {"24", "22", "20", "18"},
		"python":   {"3.14", "3.13", "3.12", "3.11", "3.10", "3.9"},
	}
}

type repoSpec struct {
	compType string
	repo     string
	patterns []*regexp.Regexp
	minMaj   int
	minMin   int
	maxCount int
}

var officialRepoSpecs = []repoSpec{
	{
		compType: "php",
		repo:     "php",
		patterns: []*regexp.Regexp{regexp.MustCompile(`^(\d+\.\d+)-fpm-alpine$`)},
		minMaj:   7, minMin: 4, maxCount: 12,
	},
	{
		compType: "mysql",
		repo:     "mysql",
		patterns: []*regexp.Regexp{regexp.MustCompile(`^(\d+\.\d+)$`)},
		minMaj:   5, minMin: 7, maxCount: 14,
	},
	{
		compType: "redis",
		repo:     "redis",
		patterns: []*regexp.Regexp{regexp.MustCompile(`^(\d+\.\d+)-alpine$`)},
		minMaj:   6, minMin: 0, maxCount: 12,
	},
	{
		compType: "mongodb",
		repo:     "mongo",
		patterns: []*regexp.Regexp{regexp.MustCompile(`^(\d+\.\d+)$`)},
		minMaj:   5, minMin: 0, maxCount: 10,
	},
	{
		compType: "postgres",
		repo:     "postgres",
		patterns: []*regexp.Regexp{regexp.MustCompile(`^(\d+)-alpine$`)},
		minMaj:   12, minMin: 0, maxCount: 10,
	},
	{
		compType: "nodejs",
		repo:     "node",
		patterns: []*regexp.Regexp{regexp.MustCompile(`^(\d+)-slim$`)},
		minMaj:   16, minMin: 0, maxCount: 12,
	},
	{
		compType: "python",
		repo:     "python",
		patterns: []*regexp.Regexp{regexp.MustCompile(`^(\d+\.\d+)-slim$`)},
		minMaj:   3, minMin: 8, maxCount: 10,
	},
}

type versionProvider struct {
	name    string // source label saved in cache
	kind    string // "registry-v2" | "hub-api" | "github-official"
	baseURL string
}

var defaultVersionProviders = []versionProvider{
	{name: "dockerhub", kind: "registry-v2", baseURL: "https://registry-1.docker.io"},
	{name: "registry-mirror", kind: "registry-v2", baseURL: "https://dockerproxy.net"},
	{name: "dockerhub", kind: "hub-api", baseURL: "https://hub.docker.com"},
	{name: "official-images", kind: "github-official", baseURL: "https://raw.githubusercontent.com/docker-library/official-images/master/library"},
}

var wwwAuthParamRe = regexp.MustCompile(`(\w+)="([^"]+)"`)

func (m *Manager) versionsCachePath() string {
	return filepath.Join(m.cfg.DataDir, "data", "image-versions-cache.json")
}

// GetVersions returns cached component versions immediately (0ms delay),
// loading from disk if present and triggering an async background refresh if expired.
func (m *Manager) GetVersions(ctx context.Context) VersionCatalog {
	m.verMu.Lock()
	if m.verCache == nil {
		if raw, err := os.ReadFile(m.versionsCachePath()); err == nil {
			var loaded VersionCatalog
			if json.Unmarshal(raw, &loaded) == nil && len(loaded.Versions) > 0 {
				loaded.Versions = mergeVersionMaps(loaded.Versions, DefaultComponentVersions())
				loaded.TTLHours = int(versionCacheTTL.Hours())
				m.verCache = &loaded
			}
		}
	}
	var cat VersionCatalog
	if m.verCache != nil {
		cat = cloneCatalog(*m.verCache)
	} else {
		cat = VersionCatalog{
			Versions:  DefaultComponentVersions(),
			Source:    "builtin",
			UpdatedAt: 0,
			TTLHours:  int(versionCacheTTL.Hours()),
		}
	}
	stale := cat.UpdatedAt == 0 || time.Since(time.Unix(cat.UpdatedAt, 0)) > versionCacheTTL
	shouldBg := stale && !m.verRefreshing
	if shouldBg {
		m.verRefreshing = true
	}
	m.verMu.Unlock()

	if shouldBg {
		go func() {
			bgCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()
			_, _, _ = m.RefreshVersions(bgCtx)
		}()
	}
	return cat
}

// RefreshVersions races official Docker Hub, Registry v2 mirrors, and official-images manifests
// so both overseas and Mainland China hosts sync quickly, then persists to 24h disk cache.
func (m *Manager) RefreshVersions(ctx context.Context) (VersionCatalog, int, error) {
	return m.refreshVersionsWithProviders(ctx, defaultVersionProviders)
}

func (m *Manager) refreshVersionsFromBase(ctx context.Context, baseURL string) (VersionCatalog, int, error) {
	return m.refreshVersionsWithProviders(ctx, []versionProvider{
		{name: "dockerhub", kind: "hub-api", baseURL: baseURL},
	})
}

func (m *Manager) refreshVersionsWithProviders(ctx context.Context, providers []versionProvider) (VersionCatalog, int, error) {
	m.verMu.Lock()
	m.verRefreshing = true
	m.verMu.Unlock()
	defer func() {
		m.verMu.Lock()
		m.verRefreshing = false
		m.verMu.Unlock()
	}()

	client := &http.Client{Timeout: 8 * time.Second}
	fetched := make(map[string][]string)
	okCount := 0
	var firstErr error
	activeSource := "builtin"

	// Step 1: Race providers on the first spec ("php") so the fastest reachable endpoint wins immediately.
	probeSpec := officialRepoSpecs[0]
	winner, probeTags, probeErr := pickFastestProvider(ctx, client, providers, probeSpec)
	if probeErr != nil {
		firstErr = probeErr
	} else {
		activeSource = winner.name
		if len(probeTags) > 0 {
			fetched[probeSpec.compType] = probeTags
			okCount++
		}

		// Step 2: Fetch the remaining 6 repos with bounded concurrency (3) + single retry / fallback
		// so public mirrors do not rate-limit burst connections.
		var wg sync.WaitGroup
		var resMu sync.Mutex
		sem := make(chan struct{}, 3)
		for _, spec := range officialRepoSpecs[1:] {
			sp := spec
			wg.Add(1)
			go func() {
				defer wg.Done()
				sem <- struct{}{}
				defer func() { <-sem }()
				tags, err := fetchRepoVersionsFromProvider(ctx, client, winner, sp)
				if err != nil || len(tags) == 0 {
					// Quick retry once on the winning provider, then fallback to remaining providers if still failing
					if t2, e2 := fetchRepoVersionsFromProvider(ctx, client, winner, sp); e2 == nil && len(t2) > 0 {
						tags, err = t2, nil
					} else {
						for _, alt := range providers {
							if alt.baseURL == winner.baseURL && alt.kind == winner.kind {
								continue
							}
							if alt.kind == "github-official" {
								if t3, e3 := fetchRepoVersionsFromProvider(ctx, client, alt, sp); e3 == nil && len(t3) > 0 {
									tags, err = t3, nil
									break
								}
							}
						}
					}
				}
				resMu.Lock()
				defer resMu.Unlock()
				if err != nil {
					if firstErr == nil {
						firstErr = fmt.Errorf("%s: %w", sp.repo, err)
					}
					return
				}
				if len(tags) > 0 {
					fetched[sp.compType] = tags
					okCount++
				}
			}()
		}
		wg.Wait()
	}

	merged := mergeVersionMaps(fetched, DefaultComponentVersions())
	source := "builtin"
	updatedAt := int64(0)
	if okCount > 0 {
		source = activeSource
		updatedAt = time.Now().Unix()
	} else {
		m.verMu.Lock()
		if m.verCache != nil && m.verCache.UpdatedAt > 0 {
			merged = mergeVersionMaps(m.verCache.Versions, DefaultComponentVersions())
			source = m.verCache.Source
			updatedAt = m.verCache.UpdatedAt
		}
		m.verMu.Unlock()
	}

	cat := VersionCatalog{
		Versions:  merged,
		Source:    source,
		UpdatedAt: updatedAt,
		TTLHours:  int(versionCacheTTL.Hours()),
	}

	m.verMu.Lock()
	cp := cloneCatalog(cat)
	m.verCache = &cp
	m.verMu.Unlock()

	if okCount > 0 {
		_ = os.MkdirAll(filepath.Dir(m.versionsCachePath()), 0o755)
		if b, err := json.MarshalIndent(cat, "", "  "); err == nil {
			_ = os.WriteFile(m.versionsCachePath(), b, 0o644)
		}
	}

	if okCount == 0 && firstErr != nil {
		return cat, 0, firstErr
	}
	return cat, okCount, nil
}

func pickFastestProvider(ctx context.Context, client *http.Client, providers []versionProvider, spec repoSpec) (versionProvider, []string, error) {
	if len(providers) == 0 {
		return versionProvider{}, nil, fmt.Errorf("no version providers configured")
	}
	if len(providers) == 1 {
		tags, err := fetchRepoVersionsFromProvider(ctx, client, providers[0], spec)
		return providers[0], tags, err
	}

	probeCtx, cancel := context.WithTimeout(ctx, 7*time.Second)
	defer cancel()

	type probeResult struct {
		provider versionProvider
		tags     []string
		err      error
	}
	ch := make(chan probeResult, len(providers))
	for _, p := range providers {
		prov := p
		go func() {
			tags, err := fetchRepoVersionsFromProvider(probeCtx, client, prov, spec)
			if err == nil && len(tags) == 0 {
				err = fmt.Errorf("empty tag list")
			}
			ch <- probeResult{provider: prov, tags: tags, err: err}
		}()
	}

	var lastErr error
	for i := 0; i < len(providers); i++ {
		res := <-ch
		if res.err == nil && len(res.tags) > 0 {
			cancel() // cancel slower / blocked probes immediately
			return res.provider, res.tags, nil
		}
		if res.err != nil {
			lastErr = fmt.Errorf("%s (%s): %w", res.provider.name, res.provider.baseURL, res.err)
		}
	}
	if lastErr == nil {
		lastErr = fmt.Errorf("all image version sources returned empty lists")
	}
	return versionProvider{}, nil, lastErr
}

func fetchRepoVersionsFromProvider(ctx context.Context, client *http.Client, prov versionProvider, spec repoSpec) ([]string, error) {
	switch prov.kind {
	case "registry-v2":
		return fetchRegistryV2RepoVersions(ctx, client, prov.baseURL, spec)
	case "github-official":
		return fetchOfficialImagesManifestVersions(ctx, client, prov.baseURL, spec)
	default:
		return fetchDockerHubRepoVersions(ctx, client, prov.baseURL, spec)
	}
}

// fetchRegistryV2RepoVersions queries standard OCI/Docker Registry v2 /v2/library/<repo>/tags/list
// with automatic Bearer WWW-Authenticate token exchange.
func fetchRegistryV2RepoVersions(ctx context.Context, client *http.Client, baseURL string, spec repoSpec) ([]string, error) {
	tagsURL := fmt.Sprintf("%s/v2/library/%s/tags/list", strings.TrimRight(baseURL, "/"), spec.repo)
	doReq := func(bearer string) (*http.Response, error) {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, tagsURL, nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("Accept", "application/json")
		req.Header.Set("User-Agent", "YiPanel-VersionCatalog/1.0")
		if bearer != "" {
			req.Header.Set("Authorization", "Bearer "+bearer)
		}
		return client.Do(req)
	}

	resp, err := doReq("")
	if err != nil {
		return nil, err
	}
	if resp.StatusCode == http.StatusUnauthorized {
		wwwAuth := resp.Header.Get("Www-Authenticate")
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		_ = resp.Body.Close()
		token, tokErr := fetchRegistryBearerToken(ctx, client, wwwAuth)
		if tokErr != nil {
			return nil, tokErr
		}
		resp, err = doReq(token)
		if err != nil {
			return nil, err
		}
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, err
	}
	var parsed struct {
		Tags []string `json:"tags"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, err
	}
	return filterAndSortVersions(parsed.Tags, spec), nil
}

func fetchRegistryBearerToken(ctx context.Context, client *http.Client, wwwAuth string) (string, error) {
	params := map[string]string{}
	for _, m := range wwwAuthParamRe.FindAllStringSubmatch(wwwAuth, -1) {
		params[strings.ToLower(m[1])] = m[2]
	}
	realm := params["realm"]
	if realm == "" {
		return "", fmt.Errorf("missing bearer realm in Www-Authenticate")
	}
	u, err := url.Parse(realm)
	if err != nil {
		return "", err
	}
	q := u.Query()
	if params["service"] != "" {
		q.Set("service", params["service"])
	}
	if params["scope"] != "" {
		q.Set("scope", params["scope"])
	}
	u.RawQuery = q.Encode()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "YiPanel-VersionCatalog/1.0")
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("token HTTP %d", resp.StatusCode)
	}
	var parsed struct {
		Token       string `json:"token"`
		AccessToken string `json:"access_token"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&parsed); err != nil {
		return "", err
	}
	if parsed.Token != "" {
		return parsed.Token, nil
	}
	if parsed.AccessToken != "" {
		return parsed.AccessToken, nil
	}
	return "", fmt.Errorf("empty bearer token")
}

// fetchOfficialImagesManifestVersions parses Docker's canonical official-images library/<repo> file.
func fetchOfficialImagesManifestVersions(ctx context.Context, client *http.Client, baseURL string, spec repoSpec) ([]string, error) {
	manifestURL := fmt.Sprintf("%s/%s", strings.TrimRight(baseURL, "/"), spec.repo)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, manifestURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "YiPanel-VersionCatalog/1.0")
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	var rawTags []string
	sc := bufio.NewScanner(io.LimitReader(resp.Body, 2<<20))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if strings.HasPrefix(line, "Tags:") || strings.HasPrefix(line, "SharedTags:") {
			parts := strings.SplitN(line, ":", 2)
			if len(parts) == 2 {
				for _, t := range strings.Split(parts[1], ",") {
					t = strings.TrimSpace(t)
					if t != "" {
						rawTags = append(rawTags, t)
					}
				}
			}
		}
	}
	return filterAndSortVersions(rawTags, spec), nil
}

func fetchDockerHubRepoVersions(ctx context.Context, client *http.Client, baseURL string, spec repoSpec) ([]string, error) {
	var rawTags []string
	nextURL := fmt.Sprintf("%s/v2/repositories/library/%s/tags?page_size=100&ordering=last_updated", strings.TrimRight(baseURL, "/"), spec.repo)

	for page := 0; page < 3 && nextURL != ""; page++ {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, nextURL, nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("Accept", "application/json")
		req.Header.Set("User-Agent", "YiPanel-VersionCatalog/1.0")
		resp, err := client.Do(req)
		if err != nil {
			return nil, err
		}
		body, rErr := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
		_ = resp.Body.Close()
		if rErr != nil {
			return nil, rErr
		}
		if resp.StatusCode != http.StatusOK {
			return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
		}
		var parsed struct {
			Next    string `json:"next"`
			Results []struct {
				Name string `json:"name"`
			} `json:"results"`
		}
		if err := json.Unmarshal(body, &parsed); err != nil {
			return nil, err
		}
		for _, item := range parsed.Results {
			rawTags = append(rawTags, item.Name)
		}
		nextURL = parsed.Next
		if len(filterAndSortVersions(rawTags, spec)) >= spec.maxCount {
			break
		}
	}

	return filterAndSortVersions(rawTags, spec), nil
}

func filterAndSortVersions(rawTags []string, spec repoSpec) []string {
	seen := map[string]struct{}{}
	for _, tg := range rawTags {
		if v, ok := extractMatchingVersion(tg, spec); ok {
			seen[v] = struct{}{}
		}
	}
	out := make([]string, 0, len(seen))
	for v := range seen {
		out = append(out, v)
	}
	sortVersionsDesc(out)
	if len(out) > spec.maxCount {
		out = out[:spec.maxCount]
	}
	return out
}

func extractMatchingVersion(tag string, spec repoSpec) (string, bool) {
	low := strings.ToLower(tag)
	if strings.Contains(low, "rc") || strings.Contains(low, "alpha") || strings.Contains(low, "beta") || strings.Contains(low, "dev") {
		return "", false
	}
	for _, re := range spec.patterns {
		m := re.FindStringSubmatch(tag)
		if len(m) == 2 {
			maj, min := parseSemverPair(m[1])
			if maj < spec.minMaj || (maj == spec.minMaj && min < spec.minMin) {
				return "", false
			}
			return m[1], true
		}
	}
	return "", false
}

func parseSemverPair(v string) (int, int) {
	parts := strings.Split(v, ".")
	maj, _ := strconv.Atoi(parts[0])
	min := 0
	if len(parts) > 1 {
		min, _ = strconv.Atoi(parts[1])
	}
	return maj, min
}

func sortVersionsDesc(list []string) {
	sort.Slice(list, func(i, j int) bool {
		aMaj, aMin := parseSemverPair(list[i])
		bMaj, bMin := parseSemverPair(list[j])
		if aMaj != bMaj {
			return aMaj > bMaj
		}
		if aMin != bMin {
			return aMin > bMin
		}
		return len(list[i]) > len(list[j])
	})
}

// mergeVersionMaps unions primary (already capped per spec.maxCount) with every builtin fallback
// so classic LTS releases (e.g. MySQL 8.0 / 5.7, PHP 7.4) are never truncated by newer releases.
func mergeVersionMaps(primary, fallback map[string][]string) map[string][]string {
	out := make(map[string][]string)
	keys := map[string]struct{}{}
	for k := range fallback {
		keys[k] = struct{}{}
	}
	for k := range primary {
		keys[k] = struct{}{}
	}
	for k := range keys {
		seen := map[string]struct{}{}
		var merged []string
		for _, v := range primary[k] {
			if _, ok := seen[v]; !ok && v != "" {
				seen[v] = struct{}{}
				merged = append(merged, v)
			}
		}
		for _, v := range fallback[k] {
			if _, ok := seen[v]; !ok && v != "" {
				seen[v] = struct{}{}
				merged = append(merged, v)
			}
		}
		sortVersionsDesc(merged)
		out[k] = merged
	}
	return out
}

func cloneCatalog(c VersionCatalog) VersionCatalog {
	cp := c
	cp.Versions = make(map[string][]string, len(c.Versions))
	for k, v := range c.Versions {
		cp.Versions[k] = append([]string(nil), v...)
	}
	return cp
}
