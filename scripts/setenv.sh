export KAFKA_BROKER_SASL_USERNAME=broke
export KAFKA_BROKER_SASL_PASSWORD='<<password>>'

export KAFKA_ADMIN_SASL_USERNAME=kafka-admin
export KAFKA_ADMIN_SASL_PASSWORD='<<password>>'

export KAFKA_SASL_USERNAME=delivery-service
export KAFKA_SASL_PASSWORD='<<password>>'
export KAFKA_MATCHING_SASL_USERNAME=matching-service
export KAFKA_MATCHING_SASL_PASSWORD='<<password>>'

export KAFKA_KEYSTORE_PASSWORD='jkskeystore'
export KAFKA_KEY_PASSWORD='<<password>>'

export KAFKA_UI_SASL_USERNAME=kafka-ui
export KAFKA_UI_SASL_PASSWORD='<<password>>'

export KAFKA_SSL_CAFILE='<<path to broker public cert>>'

export DB_NAME='routerunner'
export DB_DB_ROLE_NAME='appuser'
export DB_ROLE_PASSWORD='<<password>>'

export DATABASE_URL='postgresql+asyncpg://appuser:<<password>>@postgres:5432/routerunner'