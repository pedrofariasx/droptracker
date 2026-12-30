# DropTracker: análise de produto

## Oportunidade

A [página pública do Rastreio.net](https://get.rastreio.net/) apresenta importação de pedidos por integrações de e-commerce, cobertura anunciada de mais de 30 transportadoras, notificações editáveis por e-mail, WhatsApp e SMS, página de rastreio com a marca da loja, histórico de envios, indicadores de prazo e fluxo de trocas e devoluções. São recursos anunciados, não validados em uma conta do produto.

O DropTracker oferece consulta à Cainiao, normalização de eventos, API pública simples, painel administrativo, importação CSV em lote, página pública de acompanhamento (`/t/{token}`) com marca da loja, caixa de exceções operacionais (`/excecoes`), alertas por SMTP com link público e reenvio auditado. A oportunidade é atender lojas de dropshipping que querem controlar os dados, a infraestrutura e a comunicação com o cliente. O diferencial não é ter mais canais: é importar entregas com pouco atrito, tornar exceções visíveis e explicar exatamente o que aconteceu com cada aviso.

| Prioridade | Função | Valor e critério de entrega | Estado |
| --- | --- | --- | --- |
| 1 | Importação CSV com prévia | Evita cadastro unitário. Validar e-mail, código e loja; reportar erros por linha; reimportar sem duplicar. | Entregue (`POST /import/preview`, `POST /import/commit`) |
| 2 | Página de rastreio com marca da loja | Oferece um destino para os avisos e reduz consultas ao suporte. Exibir só os eventos ao cliente, com link opaco; nunca expor e-mail ou cadastro pela página. | Entregue (`GET /t/{token}`, rotação/revogação, integração SMTP) |
| 3 | Caixa de exceções operacionais | Mostrar falha de entrega, códigos sem movimentação e falhas de comunicação. | Entregue (`GET /exceptions` e tela `/excecoes`) |
| 4 | Gestão de notificações | Envio de teste, reenvio auditado, preferências de link e marca; modelos editáveis e sinais de bounce ficam para etapas seguintes. | Parcial (teste SMTP, reenvio auditado e preferências entregues) |
| 5 | Primeira integração de loja | Escolher Shopify, WooCommerce ou outra plataforma conforme a demanda dos primeiros lojistas. Importar por webhooks autenticados e reconciliar por pedido, com deduplicação. | Planejado |
| 6 | Rastreio nacional e novos canais | Adicionar adaptadores para transportadoras solicitadas pelos lojistas. WhatsApp/SMS só após medir custo, adesão, preferências de contato e ganho sobre e-mail. | Planejado |

**Mais tarde:** trocas e devoluções exigem regras de elegibilidade, etiquetas, aprovação e integração com reembolso. Priorize esse fluxo apenas quando o produto já importar e acompanhar pedidos com confiabilidade. Para ofertar múltiplas lojas independentes, introduza escopo por organização, isolamento de dados, credenciais e permissões antes de habilitar acesso para terceiros.

**Como medir:** acompanhe o tempo até o primeiro código monitorado, a proporção de entregas vinculadas sem trabalho manual, a demora entre uma mudança observada e o aceite SMTP, a taxa de falhas de aviso e os chamados de “onde está meu pedido?” a cada 100 entregas. Não trate aceite SMTP como entrega nem confunda cobertura atual da Cainiao com cobertura de todas as transportadoras.
