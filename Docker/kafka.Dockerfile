FROM apache/kafka:3.9.0

COPY --chown=appuser:appuser config/kafka.properties /mnt/shared/config/server.properties
COPY Docker/kafka-entrypoint.sh /usr/local/bin/kafka-entrypoint.sh
RUN chmod +x /usr/local/bin/kafka-entrypoint.sh

EXPOSE 9092 9093

ENTRYPOINT ["/usr/local/bin/kafka-entrypoint.sh"]