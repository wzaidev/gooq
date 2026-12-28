#!/usr/bin/env bash
# Download and extract one pinned official Linux QQ module profile for gooq-signer.
#
# The package is only a transport: both the package SHA-256 and every extracted
# member hash are pinned below and verified before anything is written to the
# output directory. The official QQ module is not redistributed in this repo.
set -euo pipefail

LIBBUGLY_SHA256="b4c78ae60326e7c68b9f026d5c43a8db1ad19ab4069a11a3468a498b9ee8599d"
LIBCRBASE_SHA256="5c4ef5b297291301eb40c4ae48d31083830132b146bac3c21a68e080ec71fc8e"

usage() {
  cat <<'EOF'
Usage: fetch-qq-module.sh --profile <version> --output <directory> [options]

Download a pinned official Linux QQ package, verify its SHA-256, extract the
native signing files and write a verified module.json.

Supported profiles:
  3.2.35-54395   RPM package, wrapper.node SHA-256 dc5209e2...70328
  3.2.36-55123   DEB package, wrapper.node SHA-256 9587c669...3a973
  3.2.19-39038   no pinned package source in this repository; prepare manually

Options:
  --profile <version>   Pinned QQ profile version (default: 3.2.35-54395)
  --output <dir>        Destination module directory (required)
  --package <file>      Use an already downloaded package (hash is still verified)
  --force               Overwrite the four module files if they already exist
  -h, --help            Show this help

The output directory will contain:
  module.json  wrapper.node  libbugly.so  libcrbase.so
EOF
}

die() {
  echo "fetch-qq-module: $*" >&2
  exit 1
}

sha256_file() {
  if command -v sha256sum >/dev/null 2>&1; then
    sha256sum "$1" | awk '{print $1}'
  elif command -v shasum >/dev/null 2>&1; then
    shasum -a 256 "$1" | awk '{print $1}'
  else
    die "required tool not found: sha256sum or shasum"
  fi
}

need_one_of() {
  local description="$1"
  shift
  local tool
  for tool in "$@"; do
    if command -v "$tool" >/dev/null 2>&1; then
      return 0
    fi
  done
  die "required tool not found (${description}): $*"
}

find_member() {
  local name="$1"
  if [[ -f "${extract_root}/opt/QQ/resources/app/${name}" ]]; then
    printf '%s\n' "${extract_root}/opt/QQ/resources/app/${name}"
    return 0
  fi
  local matches count
  matches="$(find "${extract_root}" -type f -name "${name}" -print 2>/dev/null | head -n 5 || true)"
  count="$(printf '%s\n' "${matches}" | sed '/^$/d' | wc -l | tr -d ' ')"
  if [[ "${count}" != "1" ]]; then
    die "could not uniquely locate ${name} in package (matches: ${count:-0})"
  fi
  printf '%s\n' "${matches}"
}

output_dir=""
package_file=""
force=0
profile=""

while [[ $# -gt 0 ]]; do
  case "$1" in
    --profile)
      [[ $# -ge 2 ]] || die "--profile requires a value"
      profile="$2"
      shift 2
      ;;
    --output)
      [[ $# -ge 2 ]] || die "--output requires a value"
      output_dir="$2"
      shift 2
      ;;
    --package)
      [[ $# -ge 2 ]] || die "--package requires a file"
      package_file="$2"
      shift 2
      ;;
    --force)
      force=1
      shift
      ;;
    -h|--help)
      usage
      exit 0
      ;;
    *)
      die "unknown argument: $1 (use --help)"
      ;;
  esac
done

if [[ -z "${profile}" ]]; then
  profile="3.2.35-54395"
fi
[[ -n "${output_dir}" ]] || { usage >&2; die "--output is required"; }

case "${profile}" in
  3.2.35-54395)
    package_url="https://github.com/soloxiaoye2022/QQ-Linux/releases/download/3.2.35-54395/QQ-3.2.35-54395-amd64.rpm"
    package_sha256="dfd8d3dd6b699e5f1ad6855e4f3e5a6a76683d4cfeaf0052f5514c26e6aa5077"
    package_ext="rpm"
    offset="0x6856284"
    wrapper_sha256="dc5209e20002735e31a20c9cded0a807d1db4779277dec66c9221ea28a870328"
    ;;
  3.2.36-55123)
    package_url="https://github.com/soloxiaoye2022/QQ-Linux/releases/download/3.2.36-55123/QQ-3.2.36-55123-amd64.deb"
    package_sha256="92336673431dee3a06f5bb5143bac0127617515c10383e712791106ad3314a9f"
    package_ext="deb"
    offset="0x69225AC"
    wrapper_sha256="9587c669adbfc5e785bdc4c5eed063ff4c19833dad2558afac88410f84d3a973"
    ;;
  3.2.19-39038)
    die "profile 3.2.19-39038 has no pinned package URL/SHA-256 in this repository; prepare a verified module directory manually or use 3.2.35-54395 / 3.2.36-55123"
    ;;
  *)
    die "unsupported profile '${profile}' (supported: 3.2.35-54395, 3.2.36-55123)"
    ;;
esac

tmp_dir="$(mktemp -d "${TMPDIR:-/tmp}/gooq-fetch-module.XXXXXX")"
cleanup() {
  rm -rf "${tmp_dir}"
}
trap cleanup EXIT

if [[ -n "${package_file}" ]]; then
  [[ -f "${package_file}" ]] || die "package file not found: ${package_file}"
  package_path="$(cd "$(dirname "${package_file}")" && pwd)/$(basename "${package_file}")"
  case "${package_path}" in
    *.deb|*.rpm) ;;
    *) die "package file must end in .deb or .rpm: ${package_file}" ;;
  esac
else
  need_one_of "curl or wget" curl wget
  package_path="${tmp_dir}/package.${package_ext}"
  echo "Downloading pinned package for profile ${profile}..."
  if command -v curl >/dev/null 2>&1; then
    curl -fL --retry 3 --retry-delay 2 --connect-timeout 20 -o "${package_path}" "${package_url}"
  else
    wget -O "${package_path}" "${package_url}"
  fi
fi

actual_package_sha256="$(sha256_file "${package_path}")"
if [[ "${actual_package_sha256}" != "${package_sha256}" ]]; then
  die "package SHA-256 mismatch: got ${actual_package_sha256}, expected ${package_sha256}"
fi
echo "Package SHA-256 verified: ${package_sha256}"

extract_root="${tmp_dir}/extract"
mkdir -p "${extract_root}"
package_format="${package_path##*.}"
case "${package_format}" in
  deb)
    if command -v dpkg-deb >/dev/null 2>&1; then
      dpkg-deb -x "${package_path}" "${extract_root}"
    elif command -v bsdtar >/dev/null 2>&1; then
      bsdtar -xf "${package_path}" -C "${extract_root}"
    else
      die "extracting .deb requires dpkg-deb or bsdtar"
    fi
    ;;
  rpm)
    if command -v bsdtar >/dev/null 2>&1; then
      bsdtar -xf "${package_path}" -C "${extract_root}"
    elif command -v rpm2cpio >/dev/null 2>&1 && command -v cpio >/dev/null 2>&1; then
      (cd "${extract_root}" && rpm2cpio "${package_path}" | cpio -idmu --quiet)
    else
      die "extracting .rpm requires bsdtar or rpm2cpio + cpio"
    fi
    ;;
  *)
    die "unsupported package format: ${package_format}"
    ;;
esac

wrapper_path="$(find_member wrapper.node)"
libbugly_path="$(find_member libbugly.so)"
libcrbase_path="$(find_member libcrbase.so)"

verify_member() {
  local name="$1" path="$2" expected="$3" actual
  actual="$(sha256_file "${path}")"
  if [[ "${actual}" != "${expected}" ]]; then
    die "${name} SHA-256 mismatch: got ${actual}, expected ${expected}"
  fi
}
verify_member "wrapper.node" "${wrapper_path}" "${wrapper_sha256}"
verify_member "libbugly.so" "${libbugly_path}" "${LIBBUGLY_SHA256}"
verify_member "libcrbase.so" "${libcrbase_path}" "${LIBCRBASE_SHA256}"

mkdir -p "${output_dir}"
output_dir="${output_dir%/}"
[[ -n "${output_dir}" ]] || die "invalid output directory"
for name in module.json wrapper.node libbugly.so libcrbase.so; do
  if [[ -e "${output_dir}/${name}" && "${force}" -ne 1 ]]; then
    die "${output_dir}/${name} already exists; pass --force to overwrite"
  fi
done

cp "${wrapper_path}" "${output_dir}/wrapper.node"
cp "${libbugly_path}" "${output_dir}/libbugly.so"
cp "${libcrbase_path}" "${output_dir}/libcrbase.so"
chmod 0644 "${output_dir}/wrapper.node" "${output_dir}/libbugly.so" "${output_dir}/libcrbase.so"

cat > "${output_dir}/module.json" <<EOF
{
  "version": "${profile}",
  "architecture": "linux-x86_64",
  "offset": "${offset}",
  "sha256": "${wrapper_sha256}",
  "dependencies": {
    "libbugly.so": "${LIBBUGLY_SHA256}",
    "libcrbase.so": "${LIBCRBASE_SHA256}"
  },
  "source_package_sha256": "${package_sha256}"
}
EOF
chmod 0644 "${output_dir}/module.json"

cat <<EOF
Prepared verified QQ module directory: ${output_dir}
  profile: ${profile}
  offset: ${offset}
  wrapper.node SHA-256: ${wrapper_sha256}
  libbugly.so SHA-256: ${LIBBUGLY_SHA256}
  libcrbase.so SHA-256: ${LIBCRBASE_SHA256}
  package SHA-256: ${package_sha256}

Example next step:
  gooq-signer -directory "${output_dir}" -version "${profile}" -token-file /protected/signer.token --listen 127.0.0.1:8080 --worker-isolation
EOF