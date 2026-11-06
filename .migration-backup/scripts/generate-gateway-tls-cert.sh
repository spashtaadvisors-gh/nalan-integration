#!/usr/bin/env bash
set -euo pipefail

script_dir="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)"
project_dir="$(cd -- "${script_dir}/.." && pwd)"
output_dir="${CERTS_DIR:-${project_dir}/certs}"
ca_dir="${LOCAL_CA_DIR:-${HOME}/.routerunner-ca}"
ca_key="${ca_dir}/root-ca.key"
ca_certificate="${ca_dir}/root-ca.crt"
leaf_days="${GATEWAY_CERT_VALIDITY_DAYS:-30}"
ca_days="${LOCAL_CA_VALIDITY_DAYS:-3650}"
dns_names="${GATEWAY_CERT_DNS_NAMES:-websocket-gateway,localhost}"

if ! [[ "$leaf_days" =~ ^[0-9]+$ ]] || (( leaf_days < 1 || leaf_days > 90 )); then
  echo "GATEWAY_CERT_VALIDITY_DAYS must be an integer from 1 to 90" >&2
  exit 1
fi
if ! [[ "$ca_days" =~ ^[0-9]+$ ]] || (( ca_days < 365 )); then
  echo "LOCAL_CA_VALIDITY_DAYS must be an integer of at least 365" >&2
  exit 1
fi

mkdir -p "$ca_dir" "$output_dir"
chmod 700 "$ca_dir" "$output_dir"

if [[ -f "$ca_key" && -f "$ca_certificate" ]]; then
  :
elif [[ ! -e "$ca_key" && ! -e "$ca_certificate" ]]; then
  openssl ecparam -name prime256v1 -genkey -noout -out "$ca_key"
  openssl req -new -x509 -key "$ca_key" -out "$ca_certificate" \
    -days "$ca_days" -sha256 -subj "/CN=Routerunner Local Development CA" \
    -addext "basicConstraints=critical,CA:TRUE,pathlen:0" \
    -addext "keyUsage=critical,keyCertSign,cRLSign" \
    -addext "subjectKeyIdentifier=hash" >/dev/null 2>&1
  chmod 600 "$ca_key"
  chmod 644 "$ca_certificate"
else
  echo "CA key and certificate must either both exist or both be absent in ${ca_dir}" >&2
  exit 1
fi

if ! openssl x509 -checkend 0 -noout -in "$ca_certificate" >/dev/null; then
  echo "Local CA certificate is expired; replace it deliberately before issuing certificates" >&2
  exit 1
fi

cp "$ca_certificate" "${output_dir}/ca.crt"
chmod 644 "${output_dir}/ca.crt"

work_dir="$(mktemp -d)"
trap 'rm -rf "$work_dir"' EXIT

leaf_key="${output_dir}/websocket-gateway.key"
leaf_csr="${work_dir}/websocket-gateway.csr"
leaf_certificate="${output_dir}/websocket-gateway.crt"
extensions="${work_dir}/gateway.ext"

openssl ecparam -name prime256v1 -genkey -noout -out "$leaf_key"
openssl req -new -key "$leaf_key" -out "$leaf_csr" \
  -subj "/CN=websocket-gateway" >/dev/null 2>&1

{
  printf '%s\n' '[server_cert]'
  printf '%s\n' 'basicConstraints=critical,CA:FALSE'
  printf '%s\n' 'keyUsage=critical,digitalSignature'
  printf '%s\n' 'extendedKeyUsage=serverAuth'
  printf '%s\n' 'subjectKeyIdentifier=hash'
  printf '%s\n' 'authorityKeyIdentifier=keyid,issuer'
  printf '%s\n' 'subjectAltName=@names'
  printf '%s\n' '[names]'
  index=1
  IFS=',' read -r -a dns_name_list <<< "$dns_names"
  for dns_name in "${dns_name_list[@]}"; do
    dns_name="${dns_name//[[:space:]]/}"
    if ! [[ "$dns_name" =~ ^[A-Za-z0-9.-]+$ ]]; then
      echo "Invalid DNS name in GATEWAY_CERT_DNS_NAMES: ${dns_name}" >&2
      exit 1
    fi
    printf 'DNS.%d = %s\n' "$index" "$dns_name"
    index=$((index + 1))
  done
  printf '%s\n' 'IP.1 = 127.0.0.1'
} > "$extensions"

openssl x509 -req -in "$leaf_csr" -CA "$ca_certificate" -CAkey "$ca_key" \
  -CAcreateserial -out "$leaf_certificate" -days "$leaf_days" -sha256 \
  -extfile "$extensions" -extensions server_cert >/dev/null 2>&1
chmod 600 "$leaf_key"
chmod 644 "$leaf_certificate"

printf 'Generated gateway HTTPS certificate in %s (valid %s days).\n' "$output_dir" "$leaf_days"
printf 'The CA signing key remains outside the project in %s.\n' "$ca_dir"
