#!/usr/bin/env bash
# Builds PostgreSQL 19.0 from the official source tarball into $PG19_DIR and starts it on port 5433
# with a superuser role "alur" (password "alur"). For machines without Docker. Safe to run again.
# Needs root (it runs initdb as the "postgres" OS user) plus gcc, make, bison, flex, readline and zlib headers.
set -euo pipefail

VERSION=19.0
SHA256=a89fd70efbad6a08c7dbed8d4872e3af30170d9e5ca9dc7906523be95b4e692d
DIR="${PG19_DIR:-/tmp/pg19}"
PORT="${PG19_PORT:-5433}"
URL="https://ftp.postgresql.org/pub/source/v$VERSION/postgresql-$VERSION.tar.bz2"

mkdir -p "$DIR/logs"
if [ ! -x "$DIR/inst/bin/postgres" ]; then
  cd "$DIR"
  curl -fsSLO "$URL"
  echo "$SHA256  postgresql-$VERSION.tar.bz2" | sha256sum -c -
  tar xjf "postgresql-$VERSION.tar.bz2"
  cd "postgresql-$VERSION"
  ./configure --prefix="$DIR/inst" --without-icu >"$DIR/logs/configure.log"
  make -j"$(nproc)" >"$DIR/logs/make.log"
  make install >"$DIR/logs/install.log"
  make -C contrib/citext install >>"$DIR/logs/install.log"
fi

id postgres >/dev/null 2>&1 || useradd -r postgres
mkdir -p "$DIR/data"
chown -R postgres:postgres "$DIR/data" "$DIR/inst" "$DIR/logs"
chmod 755 "$DIR"
if [ ! -f "$DIR/data/PG_VERSION" ]; then
  su postgres -c "$DIR/inst/bin/initdb -D $DIR/data -U postgres --auth=trust >$DIR/logs/initdb.log"
fi
if ! "$DIR/inst/bin/pg_isready" -q -h localhost -p "$PORT"; then
  su postgres -c "$DIR/inst/bin/pg_ctl -D $DIR/data -o '-p $PORT -c fsync=off -c synchronous_commit=off -c full_page_writes=off -c unix_socket_directories=/tmp' -l $DIR/logs/server.log -w start"
fi
"$DIR/inst/bin/psql" -h localhost -p "$PORT" -U postgres -Atc "select version()"
"$DIR/inst/bin/psql" -h localhost -p "$PORT" -U postgres -Atc "select 1 from pg_roles where rolname='alur'" | grep -q 1 ||
  "$DIR/inst/bin/psql" -h localhost -p "$PORT" -U postgres -qc "create role alur superuser login password 'alur'"
echo "ready: postgres://alur:alur@localhost:$PORT/postgres?sslmode=disable"
