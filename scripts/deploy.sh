#!/usr/bin/env bash
set -euo pipefail
umask 077

if (( EUID != 0 || $# != 0 )); then
    echo 'Start this script as root and pass the release archive on stdin.' >&2
    exit 2
fi

app_dir=/var/opt/music
migration_env=/etc/navse200/migrate.env
binaries=(server-linux auth-linux artist-linux users-linux)
services=(navse200-auth.service navse200-artist.service navse200-users.service)

if [[ ! -s $migration_env ]]; then
    echo "Missing migration settings at $migration_env." >&2
    exit 1
fi

exec 9>"$app_dir/.deploy.lock"
flock -w 120 9
stage=$(mktemp -d "$app_dir/.deploy.XXXXXXXX")
cleanup() {
    rm -f -- "$stage/archive.tar.gz" "$stage/release" "${binaries[@]/#/$stage/}"
    rm -f -- "$stage/"*.previous
    rmdir -- "$stage"
}
trap cleanup EXIT

cat > "$stage/archive.tar.gz"
tar -xOzf "$stage/archive.tar.gz" -- release > "$stage/release"
read -r run commit schema_version < "$stage/release"
if [[ ! $run =~ ^[1-9][0-9]{0,8}$ || ! $commit =~ ^[0-9a-f]{40}$ || ! $schema_version =~ ^[1-9][0-9]*$ ]]; then
    echo 'Invalid release manifest.' >&2
    exit 1
fi

if [[ -f $app_dir/.deploy-release ]]; then
    read -r previous_run previous_commit _ < "$app_dir/.deploy-release"
    if (( run < previous_run )); then
        echo "Skipping $commit. Run $previous_run already started deploying $previous_commit."
        exit 0
    fi
fi

for binary in "${binaries[@]}"; do
    tar -xOzf "$stage/archive.tar.gz" -- "$binary" > "$stage/$binary"
    test -s "$stage/$binary"
    chmod 0755 "$stage/$binary"
    cp -p -- "$app_dir/$binary" "$stage/$binary.previous"
done

# The transient migration service runs without root privileges.
chmod 0755 "$stage"
mv -fT -- "$stage/release" "$app_dir/.deploy-release"
migrate=(systemd-run --quiet --wait --collect --pipe --property=DynamicUser=yes
    --property="EnvironmentFile=$migration_env" "$stage/server-linux" migrate)
compatible_schema=$(sed -n 's/^NAVSE200_SCHEMA_COMPATIBILITY=//p' "$migration_env")
if [[ -n $compatible_schema && ! $compatible_schema =~ ^[1-9][0-9]*:[1-9][0-9]*$ ]]; then
    echo 'NAVSE200_SCHEMA_COMPATIBILITY must have the form release_version:database_version.' >&2
    exit 1
fi
if [[ -n $compatible_schema && $schema_version == "${compatible_schema%:*}" ]]; then
    expected="version=${compatible_schema#*:} dirty=false"
    actual=$("${migrate[@]}" version)
    if [[ $actual != "$expected" ]]; then
        echo "Expected $expected, got $actual. Deployment stopped." >&2
        exit 1
    fi
    echo "Verified PostgreSQL schema $actual for release schema $schema_version."
else
    "${migrate[@]}" up
fi

for binary in "${binaries[@]}"; do
    mv -fT -- "$stage/$binary.previous" "$app_dir/$binary.previous"
    mv -fT -- "$stage/$binary" "$app_dir/$binary"
done

systemctl restart "${services[@]}"
systemctl restart navse200-api.service
for service in "${services[@]}" navse200-api.service; do
    systemctl is-active --quiet "$service"
done

curl -fsS --retry 5 --retry-connrefused --retry-delay 2 --max-time 10 \
    -o /dev/null http://127.0.0.1:8080/health
echo "Backend $commit is healthy."
