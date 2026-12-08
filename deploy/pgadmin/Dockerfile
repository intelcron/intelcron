# pgAdmin with the development PostgreSQL already registered (`task up`, http://localhost:5050). servers.json is
# baked in, so no host file mount is needed (as with Dex); pgAdmin gets the dev password from its
# PasswordExecCommand, so nobody types it. Development only.
FROM dpage/pgadmin4:9.19.0
COPY --chown=5050:5050 servers.json /pgadmin4/servers.json
