#!/usr/bin/env bash
main() {
  set -euo pipefail

  if [[ "$#" -ne 2 || "$1" != '--outdir' || -z "$2" ]]; then
    printf 'Usage: %s --outdir <directory>\n' "$0" >&2
    return 2
  fi

  out_dir=$2
  private_key="${out_dir}/kafka-broker_privk.key"
  certificate="${out_dir}/kafka-broker_pubk.crt"
  keystore="${out_dir}/broker.keystore.jks"
  alias="${KAFKA_KEYSTORE_ALIAS:-kafka-broker}"

  command -v openssl >/dev/null 2>&1 || {
    printf 'openssl is required but was not found.\n' >&2
    return 1
  }
  command -v keytool >/dev/null 2>&1 || {
    printf 'keytool is required but was not found.\n' >&2
    return 1
  }

  mkdir -p -- "$out_dir"
  if [[ -e "$private_key" || -e "$certificate" || -e "$keystore" ]]; then
    printf 'Refusing to overwrite existing broker credentials in: %s\n' "$out_dir" >&2
    return 1
  fi

  if [[ -n "${KAFKA_KEYSTORE_PASSWORD:-}" ]]; then
    keystore_password=$KAFKA_KEYSTORE_PASSWORD
  else
    read -r -s -p "JKS keystore password: " keystore_password
    printf '\n'
  fi
  if [[ -z "$keystore_password" ]]; then
    printf 'Keystore password must not be empty.\n' >&2
    return 1
  fi

  umask 077
  openssl req \
    -x509 \
    -newkey rsa:2048 \
    -nodes \
    -days 3650 \
    -keyout "$private_key" \
    -out "$certificate" \
    -subj '/CN=kafka' \
    -addext 'subjectAltName=DNS:kafka,DNS:localhost,IP:127.0.0.1'

  temporary_directory="$(mktemp -d)"
  cleanup() {
    rm -rf -- "$temporary_directory"
  }
  trap cleanup RETURN

  pkcs12="${temporary_directory}/broker.p12"
  keystore_password_file="${temporary_directory}/keystore-password"
  printf '%s' "$keystore_password" >"$keystore_password_file"
  chmod 600 "$keystore_password_file"

  openssl pkcs12 -export \
    -inkey "$private_key" \
    -passin pass: \
    -in "$certificate" \
    -name "$alias" \
    -passout "file:${keystore_password_file}" \
    -out "$pkcs12"

  keytool -importkeystore \
    -noprompt \
    -srckeystore "$pkcs12" \
    -srcstoretype PKCS12 \
    -srcstorepass "$keystore_password" \
    -srcalias "$alias" \
    -destkeystore "$keystore" \
    -deststoretype JKS \
    -deststorepass "$keystore_password" \
    -destkeypass "$keystore_password" \
    -destalias "$alias"

  chmod 600 "$private_key" "$keystore"
  chmod 644 "$certificate"
  printf 'Created private key: %s\n' "$private_key"
  printf 'Created certificate: %s\n' "$certificate"
  printf 'Created JKS keystore: %s\n' "$keystore"
}

if [[ "${BASH_SOURCE[0]}" == "$0" ]]; then
  main "$@"
else
  (main "$@")
  return $?
fi
