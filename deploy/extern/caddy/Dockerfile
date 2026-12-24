# Caddy mit CrowdSec-Bouncer (sperrt IPs) und AppSec (blockt Angriffe auf
# bekannte Lücken). Neu bauen holt die aktuelle Caddy-2-Version:
#   docker compose build --pull caddy && docker compose up -d caddy
ARG CADDY_VERSION=2

FROM caddy:${CADDY_VERSION}-builder-alpine AS builder
# Bouncer auf einen geprüften Stand festgelegt (letzter Release-Tag ist veraltet).
ARG BOUNCER_VERSION=04726e2be2347bb1ad61f2c35dcc6ff85f206bc9
RUN xcaddy build \
    --with github.com/hslatman/caddy-crowdsec-bouncer/http@${BOUNCER_VERSION} \
    --with github.com/hslatman/caddy-crowdsec-bouncer/appsec@${BOUNCER_VERSION}

FROM caddy:${CADDY_VERSION}-alpine
COPY --from=builder /usr/bin/caddy /usr/bin/caddy
