#!/usr/bin/env bash
set -euo pipefail

output_dir="${OUTPUT_DIR:-/home/settiy}"
install_system_trust="${INSTALL_SYSTEM_TRUST:-0}"
service_names=(
  delivery-service
  matching-service
  location-service
  notification-service
  outbox-service
  mobile-auth-service
  websocket-gateway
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

echo "Created TLS certificates in ${output_dir}"

if [[ "$install_system_trust" == "1" ]]; then
  if command -v update-ca-certificates >/dev/null 2>&1; then
    if [[ "${EUID:-$(id -u)}" -ne 0 ]]; then
      if command -v sudo >/dev/null 2>&1 && sudo -n true >/dev/null 2>&1; then
        exec sudo -n env OUTPUT_DIR="$output_dir" INSTALL_SYSTEM_TRUST=1 bash "$0"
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
