# Droptracker

API de rastreio em Go, sem navegador, cookies ou dependências externas. O Droptracker entrega um contrato próprio em português: status padronizado, transportadora de destino, último evento e histórico ordenado e sem duplicatas.

## Executar

```sh
ADDR=127.0.0.1:18080 go run .
```

Em outro terminal:

```sh
curl -i "http://127.0.0.1:18080/rastreio/${CODIGO_DE_RASTREIO}"
```

Sem `ADDR`, o serviço escuta em `127.0.0.1:8080`. Não há autenticação para exposição pública.

### Modo de rastreio

Use `.env.example` como modelo para o `.env` local. Defina `STATUS_MODE` e reinicie o serviço. A variável de ambiente do processo, se definida, tem prioridade sobre o arquivo.

| Valor | Comportamento |
| --- | --- |
| `standard` (padrão) | Exibe o histórico completo normalizado e os dados disponíveis da rota e da transportadora. |
| `customer` | Exibe marcos confirmados de preparação, embalagem, envio, recebimento pela transportadora, triagem, distribuição, atualização de entrega, saída para entrega e entrega. Omite países, alfândega, transferências internacionais, nomes de transportadoras e códigos internos. |

Em `customer`, `total_eventos` e `ultimo_evento` se referem apenas aos eventos visíveis. Se nenhum marco estiver disponível, o histórico fica vazio. O modo não altera o status confirmado nem afirma que o envio é nacional. Não substitui informações obrigatórias sobre o envio.

Se o rastreio identificar o Brasil como destino e informar uma cidade entre colchetes em um evento de triagem, distribuição ou saída para entrega no destino, `customer` inclui apenas esse prefixo, como `[Nova Serrana] Pacote no centro de distribuição local`. Se faltar o destino ou a cidade, a descrição permanece sem local.

### CORS

Para permitir que um frontend de outra origem consulte a API pelo navegador, defina no `.env`:

```dotenv
CORS_ALLOWED_ORIGINS=http://localhost:3000,https://app.example.com
```

Use origens completas, com protocolo e porta quando aplicável, sem barra final. O valor vazio desativa CORS. Apenas origens listadas recebem permissão para `GET`; não há suporte a credenciais. CORS não substitui autenticação.

### Docker Compose

```sh
docker compose up --build
```

O `docker-compose.yml` usa a configuração do `.env`. A imagem final roda sem privilégios de root. O Compose publica a API em `127.0.0.1:18080` por padrão. Para trocar a porta local, defina `HOST_PORT` no `.env`.

## Resposta

A rota `GET /rastreio/{codigo}` responde com `Content-Language: pt-BR` e substitui o JSON bruto anterior. O serviço solicita textos em `pt-BR` e preserva o texto original do evento quando o provedor não fornece uma descrição localizada. Exemplo resumido de formato:

```json
{
  "codigo": "EXEMPLO-001",
  "status": "entregue",
  "descricao_status": "Entregue",
  "origem": "China",
  "destino": "Brasil",
  "transportadora_destino": "J&T Express",
  "ultimo_evento": {
    "data_hora": "2026-12-23T20:16:34Z",
    "codigo_evento": "GTMS_SIGNED",
    "descricao": "Pacote entregue"
  },
  "total_eventos": 1,
  "eventos": [
    {
      "data_hora": "2026-12-23T20:16:34Z",
      "codigo_evento": "GTMS_SIGNED",
      "descricao": "Pacote entregue"
    }
  ]
}
```

O histórico é ordenado do mais recente ao mais antigo, com datas em UTC (RFC 3339). Eventos sem data aparecem no final, com `data_hora: null`. Duplicatas são identificadas por data, código e descrição. Os possíveis status são `entregue`, `saiu_para_entrega`, `em_transito`, `falha_na_entrega`, `coletado`, `ocorrencia`, `sem_informacoes` e `desconhecido`. Quando não há status nem eventos, a rota retorna `200` com `sem_informacoes`, `eventos: []` e `ultimo_evento: null`.

| HTTP | Significado |
| --- | --- |
| 200 | Resumo e histórico de rastreio normalizados |
| 400 | Código de rastreio inválido |
| 429 | O serviço de rastreio limitou as consultas |
| 502 | O serviço de rastreio falhou ou retornou resposta inesperada |
| 504 | O serviço de rastreio excedeu o timeout de 15 segundos |

Teste local: `go test -race ./...`.
