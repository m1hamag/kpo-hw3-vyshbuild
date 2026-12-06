FROM golang:1.24-alpine AS build
WORKDIR /src
COPY go.mod ./
COPY cmd ./cmd
COPY internal ./internal
ARG SERVICE
RUN CGO_ENABLED=0 go build -trimpath -o /out/service "./cmd/${SERVICE}" \
    && mkdir -p /out/data/app /out/runtime/tmp \
    && touch /out/data/app/.keep /out/runtime/tmp/.keep

FROM scratch
COPY --from=build /out/service /service
COPY --from=build --chown=65532:65532 /out/data /data
COPY --from=build --chown=65532:65532 /out/runtime /runtime
ENV TMPDIR=/runtime/tmp
USER 65532:65532
ENTRYPOINT ["/service"]
