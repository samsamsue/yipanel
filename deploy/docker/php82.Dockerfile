FROM php:8.2-fpm-alpine

# 常用扩展：gd / pdo_mysql / mysqli / zip / opcache / bcmath / redis
RUN apk add --no-cache \
      freetype-dev libjpeg-turbo-dev libpng-dev libwebp-dev libzip-dev icu-dev tzdata \
    && cp /usr/share/zoneinfo/Asia/Shanghai /etc/localtime \
    && echo "Asia/Shanghai" > /etc/timezone \
    && docker-php-ext-configure gd --with-freetype --with-jpeg --with-webp \
    && docker-php-ext-install -j$(nproc) gd pdo_mysql mysqli zip opcache bcmath intl \
    && apk add --no-cache --virtual .build-deps $PHPIZE_DEPS \
    && pecl install redis \
    && docker-php-ext-enable redis \
    && apk del .build-deps \
    && rm -rf /tmp/pear /var/cache/apk/*
