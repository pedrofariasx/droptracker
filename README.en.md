<p align="center">
  <img src="assets/droptracker-logo.png" alt="DropTracker logo" width="640">
</p>

# DropTracker | Package Tracking API in Go

[Português (Brasil)](README.md) · **English**

Contributing, branch flow, CI, and automated releases: [CONTRIBUTING.md](CONTRIBUTING.md).

**DropTracker** is a self-hosted REST API for tracking e-commerce orders by tracking number. It returns JSON with a consistent shipment status, the latest update, and a delivery timeline. Run it on your own server with Go or Docker Compose. Response messages default to Brazilian Portuguese, with English available through configuration.

The project started as a way to help **dropshipping stores** integrate package tracking directly into their websites. Customers can follow their orders on the store's own tracking page without leaving for a third-party tracking site.

[Quick start](#quick-start) · [API reference](#api-reference) · [Configuration](#configuration) · [HTTPS deployment](#https-deployment)

## Why use DropTracker?

- **Integrate against one JSON format:** consume a consistent response without parsing the tracking provider's raw payload.
- **Show the right level of detail:** choose the full tracking history or a customer-facing timeline with preparation, dispatch, and delivery milestones. Brazilian cities appear when the provider identifies the location of a qualifying event at the destination.
- **Compare timestamps across time zones:** events are deduplicated and sorted newest first, with UTC timestamps in RFC 3339 format.
- **Host it yourself:** run with Go or Docker Compose. Public tracking requires no browser or cookies.

## Quick start

### Docker Compose

```sh
git clone https://github.com/pedrofariasx/droptracker.git
cd droptracker
docker compose up --build
```

The API is at `http://127.0.0.1:18080`; the admin panel is at `http://127.0.0.1:18080/admin/`. On first use, create the administrator with the one-time code printed by `docker compose logs droptracker`.

### Go

With Go 1.22 or later, run from the project root:

```sh
ADDR=127.0.0.1:18080 go run ./backend
```

The Go module remains at the repository root (`go.mod`); the server, services, and tests live under `backend/`.

Either example starts the API at `http://127.0.0.1:18080`. In a separate terminal, replace `YOUR-CODE` with a valid tracking number:

```sh
curl -i http://127.0.0.1:18080/rastreio/YOUR-CODE
```

## API reference

### `GET /rastreio/{codigo}`

Tracking codes must be 5 to 50 characters long, start with a letter or digit, and contain only letters, digits, and hyphens. Codes are case-insensitive. The endpoint returns JSON with `Content-Language` set to the configured language and `Cache-Control: no-store`. There is no homepage at `/`.

Illustrative response with `STATUS_MODE=customer` and `TRACKING_LANGUAGE=en-US`:

```json
{
  "codigo": "EXAMPLE-001",
  "status": "em_transito",
  "descricao_status": "Order in transit",
  "ultimo_evento": {
    "data_hora": "2026-12-23T07:50:54Z",
    "descricao": "[Nova Serrana] Package at the local distribution center"
  },
  "total_eventos": 1,
  "eventos": [
    {
      "data_hora": "2026-12-23T07:50:54Z",
      "descricao": "[Nova Serrana] Package at the local distribution center"
    }
  ]
}
```

Possible status identifiers are `coletado` (picked up), `em_transito` (in transit), `saiu_para_entrega` (out for delivery), `entregue` (delivered), `falha_na_entrega` (delivery failed), `ocorrencia` (shipment issue), `sem_informacoes` (no tracking information), and `desconhecido` (unknown). If no status or events are available, the API returns `200` with `status: "sem_informacoes"`, `eventos: []`, and `ultimo_evento: null`. Undated events appear last with `data_hora: null`.

| HTTP | Meaning |
| --- | --- |
| `200` | Tracking summary and history, including shipments without events |
| `400` | Invalid tracking code |
| `429` | The tracking provider rate-limited the request |
| `502` | The provider failed or returned an unexpected response |
| `504` | The provider did not respond within 15 seconds |

## Configuration

The `.env` file is optional. See [`.env.example`](.env.example) for supported settings. Process environment variables override file values. Docker Compose builds and runs the API and admin panel in one service; admin SQLite data persists in the `admin-data` volume. SMTP is optional. After changing configuration, run `docker compose up -d` to apply changes.

| Variable | Default | Purpose |
| --- | --- | --- |
| `STATUS_MODE` | `standard` | Full history (`standard`) or a customer-facing view (`customer`) |
| `TRACKING_LANGUAGE` | `pt-BR` | Brazilian Portuguese (`pt-BR`) or US English (`en-US`) |
| `CORS_ALLOWED_ORIGINS` | empty | Comma-separated list of allowed frontend origins |
| `HOST_PORT` | `18080` | Local port published by Docker Compose |
| `HOST_BIND` | `127.0.0.1` | Bind interface; use `0.0.0.0` only behind a proxy/firewall |
| `ADMIN_ORIGIN` | Local URL derived from the port | Exact admin origin; set the HTTPS domain in production |
| `PUBLIC_BASE_URL` | `ADMIN_ORIGIN` | Public origin used in tracking links |
| `SMTP_HOST`, `SMTP_FROM` | empty | Enable monitoring and email notifications; see the [SMTP setup](docs/admin.md#avisos-por-e-mail) |
| `ADDR` | `127.0.0.1:8080` | Bind address for `go run ./backend`; under Compose the container listens on `0.0.0.0:8080` |

Set `TRACKING_LANGUAGE=en-US` for English error messages and customer-facing labels. The setting also controls the language requested from the tracking provider. JSON field names and status identifiers stay the same across languages. The `standard` mode may retain the original provider text if no translation is available.

### Tracking modes

| Mode | What it shows |
| --- | --- |
| `standard` | Full normalized history, including origin (`origem`), destination (`destino`), destination carrier (`transportadora_destino`), and provider event code (`codigo_evento`) when available. |
| `customer` | Confirmed preparation, packing, dispatch, sorting, and delivery milestones in plain language. It omits countries, customs, international stages, carrier names, and provider event codes. |

The `customer` mode includes a city only when Brazil is the reported destination and the provider identifies the location for a destination sorting, distribution, or out-for-delivery event. `total_eventos` and `ultimo_evento` count or display only visible events. This view does not change shipment facts or replace required shipping disclosures.

### Frontend CORS

```dotenv
STATUS_MODE=customer
TRACKING_LANGUAGE=en-US
CORS_ALLOWED_ORIGINS=http://localhost:3000,https://app.example.com
```

List exact **frontend origins**, including the scheme and port when applicable, with no trailing slash. An empty list disables CORS, and credentials are not supported. CORS does not block direct API requests or replace authentication.

## HTTPS deployment

On EasyPanel or behind another reverse proxy, build the [Dockerfile](Dockerfile), terminate HTTPS at the proxy, and forward traffic to the container over **HTTP on port `8080`**. Port `18080` is only the default local port published by [Docker Compose](docker-compose.yml).

The service depends on the upstream tracking provider. The public tracking route remains unauthenticated even when the optional [admin console](docs/admin.md) is enabled. If you need restricted public tracking, configure authentication and rate limiting at the proxy before exposing the API.

## Development

```sh
go test -race ./...
go vet ./...
docker compose config -q
```
