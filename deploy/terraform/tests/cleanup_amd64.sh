#!/usr/bin/env bash
source "$(dirname "$0")/ecr_fixture.sh"
cat > "$sandbox/terraform" <<'MOCK'
#!/usr/bin/env bash
[[ $* == "output -raw image" ]] || exit 1
echo "$RELEASE_IMAGE"
MOCK
cat > "$sandbox/docker" <<'MOCK'
#!/usr/bin/env bash
case "$*" in
  *login*) read -r password; test "$password" = fake ;;
  *imagetools*0011*) echo linux/arm64 ;;
  *imagetools*) echo linux/amd64 ;;
  *) exit 99 ;;
esac
MOCK
chmod +x "$sandbox/terraform" "$sandbox/docker"
media=application/vnd.oci.image.manifest.v1+json
for i in 1 2 3 4; do printf 'sha256:%064d\t%s\t%064d\n' "$i" "$media" "$i"; done > "$TRACE.inventory"
printf 'sha256:%064d\t%s\t%064d,pinned\n' 5 "$media" 5 >> "$TRACE.inventory"
printf 'sha256:%064d\t%s\t\n' 6 "$media" >> "$TRACE.inventory"
printf 'sha256:%064d\tindex\t%064d\n' 7 7 >> "$TRACE.inventory"
printf 'sha256:%064d\t%s\t%064d\n' 11 "$media" 11 >> "$TRACE.inventory"

bash cleanup_amd64.sh > "$TRACE.preview"
grep -q 'Unused AMD64 releases: 1$' "$TRACE.preview"
no_deletion
if SCENARIO=incomplete bash cleanup_amd64.sh --delete >/dev/null 2>/dev/null; then exit 1; fi
SCENARIO=rollback bash cleanup_amd64.sh --delete > /dev/null
no_deletion
bash cleanup_amd64.sh --delete > /dev/null
[[ $(cat "$TRACE") == "$(printf 'sha256:%064d' 4)" ]]
echo "AMD64 cleanup tests passed"
