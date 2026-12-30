FROM node:22-bookworm-slim AS frontend
WORKDIR /src/admin
COPY admin/package*.json ./
RUN npm ci
COPY admin/ ./
COPY assets/droptracker-app.svg assets/droptracker-escuro.svg assets/droptracker-simbolo.svg /src/assets/
RUN npm run build

FROM golang:1.25-bookworm AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY *.go ./
COPY assets/droptracker-simbolo.svg ./assets/droptracker-simbolo.svg
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/droptracker .
RUN mkdir /out/data && chown 65532:65532 /out/data && chmod 700 /out/data

FROM scratch
COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt
COPY --from=build /out/droptracker /droptracker
COPY --from=frontend /src/admin/dist /admin-assets
COPY --from=build --chown=65532:65532 /out/data /data
USER 65532:65532
ENV ADDR=0.0.0.0:8080 ADMIN_ASSETS=/admin-assets ADMIN_DB=/data/admin.sqlite
EXPOSE 8080
ENTRYPOINT ["/droptracker"]
