export KAFKA_BROKER_SASL_USERNAME=broke
export KAFKA_BROKER_SASL_PASSWORD='<<password>>'

export KAFKA_ADMIN_SASL_USERNAME=kafka-admin
export KAFKA_ADMIN_SASL_PASSWORD='<<password>>'

export KAFKA_DELIVERY_SERVICE_USERNAME=delivery-service
export KAFKA_DELIVERY_SERVICE_PASSWORD='<<password>>'
export KAFKA_OUTBOX_EVENTS_SERVICE_USERNAME=outbox-events-service
export KAFKA_OUTBOX_EVENTS_SERVICE_PASSWORD='<<password>>'
export KAFKA_MATCHING_SERVICE_USERNAME=matching-service
export KAFKA_MATCHING_SERVICE_PASSWORD='<<password>>'
export KAFKA_PARTNER_SERVICE_USERNAME=partner-service
export KAFKA_PARTNER_SERVICE_PASSWORD='<<password>>'
export KAFKA_LOCATION_SERVICE_USERNAME=location-service
export KAFKA_LOCATION_SERVICE_PASSWORD='<<password>>'
export KAFKA_NOTIFICATION_SERVICE_USERNAME=notification-service
export KAFKA_NOTIFICATION_SERVICE_PASSWORD='<<password>>'

export KAFKA_KEYSTORE_PASSWORD='jkskeystore'
export KAFKA_KEY_PASSWORD='<<password>>'

export KAFKA_UI_SASL_USERNAME=kafka-ui
export KAFKA_UI_SASL_PASSWORD='<<password>>'

export KAFKA_SSL_CAFILE='<<path to broker public cert>>'

export DB_NAME='routerunner'
export DB_DB_ROLE_NAME='appuser'
export DB_ROLE_PASSWORD='<<password>>'

export DATABASE_URL='postgresql+asyncpg://appuser:<<password>>@postgres:5432/routerunner'