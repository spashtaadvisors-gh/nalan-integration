#!/usr/bin/env bash
set -euo pipefail

output_dir="${OUTPUT_DIR:-/home/settiy}"
install_system_trust="${INSTALL_SYSTEM_TRUST:-0}"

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

make_self_signed_cert "matching-service" "matching-service"
make_self_signed_cert "delivery-service" "delivery-service"
make_self_signed_cert "notification-service" "notification-service"
make_self_signed_cert "websocket-gateway" "websocket-gateway"

cp "$output_dir/websocket-gateway.crt" "$output_dir/websocket-gateway-ca.crt"
cp "$output_dir/notification-service.crt" "$output_dir/notification-service-ca.crt"
cp "$output_dir/matching-service.crt" "$output_dir/matching-service-ca.crt"
cp "$output_dir/delivery-service.crt" "$output_dir/delivery-service-ca.crt"
chmod 644 "$output_dir/websocket-gateway-ca.crt" "$output_dir/notification-service-ca.crt" "$output_dir/matching-service-ca.crt" "$output_dir/delivery-service-ca.crt"

echo "Created mutual TLS assets in ${output_dir}"

if [[ "$install_system_trust" == "1" ]]; then
  if command -v update-ca-certificates >/dev/null 2>&1; then
    if [[ "${EUID:-$(id -u)}" -ne 0 ]]; then
      if command -v sudo >/dev/null 2>&1 && sudo -n true >/dev/null 2>&1; then
        exec sudo -n env OUTPUT_DIR="$output_dir" INSTALL_SYSTEM_TRUST=1 bash "$0"
      fi
      echo "Skipping system trust-store installation; sudo is unavailable or requires a password"
    else
      mkdir -p /usr/local/share/ca-certificates
      for cert in "$output_dir"/websocket-gateway-ca.crt "$output_dir"/notification-service-ca.crt "$output_dir"/matching-service-ca.crt "$output_dir"/delivery-service-ca.crt; do
        cp "$cert" "/usr/local/share/ca-certificates/$(basename "$cert")"
        chmod 644 "/usr/local/share/ca-certificates/$(basename "$cert")"
      done
      update-ca-certificates >/dev/null 2>&1 || true
      echo "Installed service CA certificates in the system trust store"
    fi
  else
    echo "Skipping system trust-store installation; update-ca-certificates is unavailable"
  fi
fi
