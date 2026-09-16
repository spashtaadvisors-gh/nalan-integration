FROM provectuslabs/kafka-ui:latest

ENV KAFKA_CLUSTERS_0_NAME=routerunner-local \
    KAFKA_CLUSTERS_0_BOOTSTRAPSERVERS=kafka:9092

EXPOSE 8080
