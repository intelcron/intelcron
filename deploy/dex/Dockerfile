# Dex, a small OIDC identity provider, to try IntelCron's single sign-on locally (`task up:sso`).
# The config is baked in, so no host file mount is needed (works even when Docker Desktop does not share
# the project folder). Development only.
FROM ghcr.io/dexidp/dex:v2.46.1
COPY config.yaml /etc/dex/config.yaml
CMD ["dex", "serve", "/etc/dex/config.yaml"]
