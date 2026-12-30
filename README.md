<p align="center">
  <img src="assets/droptracker-logo.png" alt="Logo do DropTracker" width="640">
</p>

# DropTracker | API de rastreio de encomendas em Go

**Português (Brasil)** · [English](README.en.md)

Contribuições, branches, CI e releases automáticas: [CONTRIBUTING.md](CONTRIBUTING.md).

O **DropTracker** é uma API REST para rastrear pedidos de e-commerce por código de rastreio. A resposta é em JSON, com status padronizados, último evento e histórico de entrega. Rode com Go ou Docker Compose no seu próprio servidor. Os textos saem em português do Brasil por padrão, com opção de inglês. O [painel administrativo opcional](docs/admin.md) permite acompanhar a operação e gerenciar contas.

O projeto nasceu para ajudar lojas que fazem **dropshipping** a integrar o rastreio de encomendas diretamente no próprio site. Assim, os clientes podem acompanhar o pedido em uma página da loja, sem precisar sair para consultar outro serviço de rastreio.

[Início rápido](#início-rápido) · [Referência da API](#referência-da-api) · [Configuração](#configuração) · [Deploy com HTTPS](#deploy-com-https)

## Por que usar o DropTracker?

- **Integre uma vez:** consuma um formato JSON próprio, sem interpretar o esquema bruto do provedor de rastreio.
- **Mostre o que importa ao cliente:** escolha entre o histórico completo e uma linha do tempo de preparação, envio e entrega, com cidades brasileiras quando identificadas em etapas no destino.
- **Compare datas sem lidar com fusos:** os eventos são ordenados do mais recente ao mais antigo, sem duplicatas, com datas em UTC no formato RFC 3339.
- **Hospede onde preferir:** use Go ou Docker Compose. A consulta pública não precisa de navegador nem de cookies.

## Início rápido

### Docker Compose

```sh
git clone https://github.com/pedrofariasx/droptracker.git
cd droptracker
docker compose up --build
```

A API fica em `http://127.0.0.1:18080`; o painel está em `http://127.0.0.1:18080/admin/`. Na primeira abertura, crie o administrador com o código de uso único exibido por `docker compose logs droptracker`.

### Go

Com Go 1.22 ou superior, execute na raiz do projeto:

```sh
ADDR=127.0.0.1:18080 go run ./backend
```

O módulo Go permanece na raiz (`go.mod`); o servidor, os serviços e os testes ficam em `backend/`.

Nos dois exemplos, a API fica em `http://127.0.0.1:18080`. Em outro terminal, substitua `SEU-CODIGO` por um código de rastreio válido:

```sh
curl -i http://127.0.0.1:18080/rastreio/SEU-CODIGO
```

## Referência da API

### `GET /rastreio/{codigo}`

Aceita de 5 a 50 caracteres: letras, números e hífens, começando por uma letra ou número. A comparação do código não diferencia maiúsculas de minúsculas. A rota responde em JSON com `Content-Language` conforme o idioma configurado e `Cache-Control: no-store`. Não há página inicial em `/`.

Exemplo fictício no modo `customer`:

```json
{
  "codigo": "EXEMPLO-001",
  "status": "em_transito",
  "descricao_status": "Pedido em trânsito",
  "ultimo_evento": {
    "data_hora": "2026-12-23T07:50:54Z",
    "descricao": "[Nova Serrana] Pacote no centro de distribuição local"
  },
  "total_eventos": 1,
  "eventos": [
    {
      "data_hora": "2026-12-23T07:50:54Z",
      "descricao": "[Nova Serrana] Pacote no centro de distribuição local"
    }
  ]
}
```

Os status possíveis são `coletado`, `em_transito`, `saiu_para_entrega`, `entregue`, `falha_na_entrega`, `ocorrencia`, `sem_informacoes` e `desconhecido`. Se não houver status nem eventos disponíveis, a API retorna `200`, com `status: "sem_informacoes"`, `eventos: []` e `ultimo_evento: null`. Eventos sem data aparecem no final com `data_hora: null`.

| HTTP | Significado |
| --- | --- |
| `200` | Resumo e histórico de rastreio, inclusive quando não há eventos |
| `400` | Código de rastreio inválido |
| `429` | O provedor atingiu o limite de consultas |
| `502` | O provedor falhou ou retornou uma resposta inesperada |
| `504` | O provedor não respondeu dentro de 15 segundos |

## Configuração

O `.env` é opcional. Use [`.env.example`](.env.example) como referência para definir apenas as variáveis que quiser alterar. Variáveis do processo têm prioridade sobre o arquivo. O Compose constrói e inicia API e painel no mesmo serviço; o SQLite administrativo é persistido no volume `admin-data`. SMTP é opcional. Depois de alterar a configuração, rode `docker compose up -d` para aplicar as mudanças.

| Variável | Padrão | Para que serve |
| --- | --- | --- |
| `STATUS_MODE` | `standard` | Seleciona o histórico completo (`standard`) ou a visão do cliente (`customer`) |
| `TRACKING_LANGUAGE` | `pt-BR` | Seleciona português do Brasil (`pt-BR`) ou inglês dos EUA (`en-US`) |
| `CORS_ALLOWED_ORIGINS` | vazio | Lista de origens do frontend, separadas por vírgula |
| `HOST_PORT` | `18080` | Porta local publicada pelo Docker Compose |
| `HOST_BIND` | `127.0.0.1` | Interface de bind; use `0.0.0.0` apenas atrás de proxy/firewall |
| `ADMIN_ORIGIN` | URL local derivada da porta | Origem exata do painel; informe o domínio HTTPS em produção |
| `PUBLIC_BASE_URL` | `ADMIN_ORIGIN` | Origem pública usada nos links de rastreamento |
| `SMTP_HOST`, `SMTP_FROM` | vazio | Habilitam monitoramento e notificações por e-mail; veja a [configuração SMTP](docs/admin.md#avisos-por-e-mail) |
| `ADDR` | `127.0.0.1:8080` | Endereço de escuta para `go run ./backend`; no Compose, o contêiner usa `0.0.0.0:8080` |

Para responder em inglês, defina `TRACKING_LANGUAGE=en-US` no `.env`. O idioma altera as mensagens de erro, os rótulos de `customer` e o idioma solicitado ao provedor. Os nomes dos campos e os identificadores de status (como `entregue`) permanecem iguais. O modo `standard` pode manter o texto original se não houver tradução disponível no provedor.

### Histórico completo e visão do cliente

| Modo | O que aparece |
| --- | --- |
| `standard` | Histórico completo normalizado, com `origem`, `destino`, `transportadora_destino` e `codigo_evento` quando disponíveis. |
| `customer` | Marcos confirmados de preparação, embalagem, envio, triagem e entrega, com linguagem simples. Omite países, alfândega, etapas internacionais, nomes de transportadoras e códigos internos. |

No modo `customer`, a cidade só aparece se o rastreio indicar o Brasil como destino e identificar o local em uma etapa de triagem, distribuição ou saída para entrega no destino. `total_eventos` e `ultimo_evento` consideram somente os eventos exibidos. Esse modo não altera os fatos da entrega nem substitui informações obrigatórias sobre o envio.

### CORS para frontends

```dotenv
STATUS_MODE=customer
CORS_ALLOWED_ORIGINS=http://localhost:3000,https://app.example.com
```

Liste as origens exatas do **frontend**, incluindo protocolo e porta quando aplicável, sem barra final. O valor vazio desativa CORS; não há suporte a credenciais. CORS não impede consultas diretas à API nem substitui autenticação.

## Deploy com HTTPS

Para hospedar no EasyPanel ou atrás de outro proxy reverso, use o [Dockerfile](Dockerfile) e encaminhe o domínio público por HTTPS para o contêiner por **HTTP na porta `8080`**. A porta `18080` é apenas a publicação local do [Docker Compose](docker-compose.yml).

O serviço depende da disponibilidade do provedor de rastreio. A rota pública de rastreio continua sem autenticação, mesmo com o [painel administrativo](docs/admin.md) habilitado. Se precisar restringir a consulta pública, configure autenticação e limites de requisição no proxy antes de expor a API.

## Desenvolvimento

```sh
go test -race ./...
go vet ./...
docker compose config -q
```
