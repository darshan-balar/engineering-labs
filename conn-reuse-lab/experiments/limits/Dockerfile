FROM alpine:3
RUN apk add --no-cache iproute2 ethtool
COPY entrypoint.sh worker-* /
ENTRYPOINT ["sh", "/entrypoint.sh"]
