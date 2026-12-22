#!/usr/bin/env bash
set -euo pipefail

output_dir=""
install_system_trust="${INSTALL_SYSTEM_TRUST:-0}"
while [[ $# -gt 0 ]]; do
  case "$1" in
    --out-dir)
      if [[ $# -lt 2 || -z "$2" ]]; then
        echo "Error: --out-dir requires a directory" >&2
        exit 2
      fi
      output_dir="$2"
      shift 2
      ;;
    --help)
      echo "Usage: $0 --out-dir DIRECTORY"
      exit 0
      ;;
    *)
      echo "Error: unknown argument: $1" >&2
      echo "Usage: $0 --out-dir DIRECTORY" >&2
      exit 2
      ;;
  esac
done

if [[ -z "$output_dir" ]]; then
  echo "Error: --out-dir is required" >&2
  echo "Usage: $0 --out-dir DIRECTORY" >&2
  exit 2
fi

service_names=(
  delivery-service
  matching-service
  outbox-service
  admin-auth-service
)

mkdir -p "$output_dir"
chmod 700 "$output_dir"

make_self_signed_cert() {
  local name="$1"
  local dns_name="$2"
  local cert_path="$output_dir/${name}.crt"
  local key_path="$output_dir/${name}.key"

  if [[ -f "$cert_path" && -f "$key_path" ]]; then
    echo "Using existing certificate for ${name}"
    return
  fi

  openssl req -x509 -nodes -newkey rsa:2048 \
    -keyout "$key_path" \
    -out "$cert_path" \
    -days 365 \
    -subj "/CN=${dns_name}" \
    -addext "subjectAltName=DNS:${dns_name},IP:127.0.0.1" >/dev/null 2>&1

  chmod 600 "$key_path"
  chmod 644 "$cert_path"
  echo "Generated ${cert_path}"
}

for service_name in "${service_names[@]}"; do
  make_self_signed_cert "$service_name" "$service_name"
done

client_ca_certificate="$output_dir/delivery-client-ca.crt"
client_ca_key="$output_dir/delivery-client-ca.key"
if [[ ! -f "$client_ca_certificate" || ! -f "$client_ca_key" ]]; then
  openssl req -x509 -nodes -newkey rsa:2048 \
    -keyout "$client_ca_key" \
    -out "$client_ca_certificate" \
    -days 365 \
    -subj "/CN=delivery-client-ca" \
    -addext "basicConstraints=critical,CA:TRUE" \
    -addext "keyUsage=critical,keyCertSign,cRLSign" >/dev/null 2>&1
  chmod 600 "$client_ca_key"
  chmod 644 "$client_ca_certificate"
  echo "Generated ${client_ca_certificate}"
fi

make_client_cert() {
  local name="$1"
  local key_path="$output_dir/${name}.key"
  local cert_path="$output_dir/${name}.crt"
  local request_path="$output_dir/${name}.csr"

  if [[ -f "$cert_path" && -f "$key_path" ]]; then
    echo "Using existing client certificate for ${name}"
    return
  fi

  openssl req -new -nodes -newkey rsa:2048 \
    -keyout "$key_path" \
    -out "$request_path" \
    -subj "/CN=${name}" \
    -addext "extendedKeyUsage=clientAuth" \
    -addext "keyUsage=critical,digitalSignature,keyEncipherment" >/dev/null 2>&1
  openssl x509 -req -in "$request_path" \
    -CA "$client_ca_certificate" \
    -CAkey "$client_ca_key" \
    -CAcreateserial \
    -copy_extensions copy \
    -out "$cert_path" \
    -days 365 >/dev/null 2>&1
  rm -f -- "$request_path" "$output_dir/delivery-client-ca.srl"
  chmod 600 "$key_path"
  chmod 644 "$cert_path"
  echo "Generated ${cert_path}"
}

make_client_cert "web-backend-client"
make_client_cert "admin-auth-client"

echo "Created TLS certificates in ${output_dir}"

if [[ "$install_system_trust" == "1" ]]; then
  if command -v update-ca-certificates >/dev/null 2>&1; then
    if [[ "${EUID:-$(id -u)}" -ne 0 ]]; then
      if command -v sudo >/dev/null 2>&1 && sudo -n true >/dev/null 2>&1; then
        exec sudo -n env INSTALL_SYSTEM_TRUST=1 bash "$0" --out-dir "$output_dir"
      fi
      echo "Skipping system trust-store installation; sudo is unavailable or requires a password"
    else
      mkdir -p /usr/local/share/ca-certificates
      for service_name in "${service_names[@]}"; do
        cert="$output_dir/${service_name}.crt"
        cp "$cert" "/usr/local/share/ca-certificates/$(basename "$cert")"
        chmod 644 "/usr/local/share/ca-certificates/$(basename "$cert")"
      done
      update-ca-certificates >/dev/null 2>&1 || true
      echo "Installed service TLS certificates in the system trust store"
    fi
  else
    echo "Skipping system trust-store installation; update-ca-certificates is unavailable"
  fi
fi
