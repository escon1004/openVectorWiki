FROM docker.io/library/node:22-alpine

RUN apk add --no-cache git \
    && mkdir -p /data \
    && chown node:node /data

COPY --chown=node:node runner.cjs /app/runner.cjs

VOLUME ["/data"]
EXPOSE 3930
USER node
CMD ["node", "/app/runner.cjs"]
