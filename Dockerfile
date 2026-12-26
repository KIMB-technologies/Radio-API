# Packs a binary that scripts/build.sh has built into dist/. VARIANT is full or minimal.
#   sh scripts/build.sh && docker build --build-arg VARIANT=full --tag radio-api .


# Runs on the platform of the builder: it only provides files that are the same on every platform.
FROM --platform=$BUILDPLATFORM alpine:3.25 AS files
RUN apk add --no-cache ca-certificates && mkdir /data


# Build the actual image, from nothing
FROM scratch
ARG TARGETARCH
ARG TARGETVARIANT
ARG VARIANT=full

COPY --from=files /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt
COPY --from=files --chown=1000:1000 /data /data
COPY dist/radio-api-${VARIANT}-linux-${TARGETARCH}${TARGETVARIANT} /radio-api

# runtime setup
USER 1000:1000
WORKDIR /data
VOLUME /data

# We set ENV here, as we do not want to use the config file in Docker mode
#	listen on the real ports (inside of container)
ENV LISTEN_ADDR=:80 
ENV LISTEN_ADDR_TLS=:443
EXPOSE 80 443
#	the DNS server for the radios (full build only), off until LISTEN_ADDR_DNS is set
EXPOSE 53/udp 53/tcp

# ALLOWED_DOMAIN: we do not set ot, users need to decide that!
#	Docker user normally use a different container update mechanisms
ENV UPDATE_CHECK=false 
#	use absolute paths
ENV DB_FILE=/data/radio-api.db
#	enable, we have the data volume for it
ENV IMAGE_CACHE=/data/images

HEALTHCHECK --interval=30s --timeout=6s --start-period=10s CMD ["/radio-api", "healthz"]
ENTRYPOINT ["/radio-api"]
