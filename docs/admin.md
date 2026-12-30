# DropTracker Admin

## Diagnóstico

O DropTracker original expõe `GET /rastreio/{codigo}` com `net/http`. A rota valida o código, consulta a Cainiao sob demanda, normaliza e deduplica eventos, e aplica o modo `standard` ou `customer`. Não havia inventário de remessas, contas, autenticação, persistência ou métricas históricas. A saída do processo continha mensagens pontuais de erro. Não existiam endpoints administrativos ou frontend.

A SPA em `admin/` usa React, Vite, TypeScript, Tailwind, o componente Button no modelo de código local do shadcn/ui, React Router, TanStack Query e Table, Recharts, Lucide, React Hook Form, Zod e date-fns. Os fontes Go e testes ficam em `backend/`; o módulo (`go.mod`) permanece na raiz, e os comandos de execução apontam para `./backend`. O Go serve o build em `/admin/` e a API protegida em `/admin/api/`, na mesma origem. A API administrativa reutiliza o serviço de rastreio sem alterar a resposta pública. O SQLite embutido persiste contas, sessões, preferências, auditoria e observações, sem exigir PostgreSQL para uma única instância. Não compartilhe esse banco entre réplicas: uma instalação distribuída precisa de armazenamento e limites de acesso compartilhados.

## Executar

Na raiz, com Go 1.22+ e Node 22.12+:

```sh
npm --prefix admin ci
npm --prefix admin run build
export ADMIN_ORIGIN=http://127.0.0.1:8080
go run ./backend
```

Abra `http://127.0.0.1:8080/admin/`. Em um banco sem administradores, o painel exibe **Configurar primeiro administrador**. Use o código de uso único mostrado no terminal de inicialização para cadastrar nome, e-mail e senha (12 a 72 bytes). O código vale 30 minutos; reinicie o serviço se expirar. Após criar a conta, entre pela tela de login. Abra o painel somente a partir de uma origem de confiança e não compartilhe o código nem os logs privados do serviço.

Sem `ADMIN_ORIGIN`, o painel, seu banco e a coleta ficam desabilitados. Para automação, `ADMIN_BOOTSTRAP_EMAIL` e `ADMIN_BOOTSTRAP_PASSWORD` podem ser definidos juntos para criar a primeira conta sem o formulário. O Go lê a senha somente do ambiente do processo; remova-a depois da criação. Se o banco já tiver contas, não é gerado código e as variáveis não alteram credenciais existentes.

`ADMIN_DB` e `ADMIN_ASSETS` podem sobrescrever `data/admin.sqlite` e `admin/dist`. Para desenvolvimento com recarga automática, execute `npm --prefix admin run dev`, mantendo o Go na porta `8080` e definindo `ADMIN_ORIGIN=http://127.0.0.1:5173` no Go: `go run ./backend`. Use sempre `127.0.0.1`, sem alternar com `localhost`.

O `docker-compose.yml` é unificado: compila frontend e backend na mesma imagem, executa um serviço e mantém o SQLite no volume `admin-data`. Localmente, o painel fica em `http://127.0.0.1:18080/admin/` por padrão.

Em produção, configure `ADMIN_ORIGIN=https://painel.example.com` e `PUBLIC_BASE_URL=https://rastreio.example.com` com os domínios reais e execute:

```sh
docker compose up --build -d
```

O proxy deve terminar TLS e encaminhar `/admin/`, `/admin/api/`, `/t/` e `/rastreio/` ao mesmo serviço, sem reescrever `Origin`. O contêiner escuta na porta `8080`. O Compose publica em loopback por padrão (`HOST_BIND=127.0.0.1`); para acesso via proxy, configure `HOST_BIND=0.0.0.0` junto com firewall e rede restrita. Persista e proteja o volume `admin-data`. Use backups consistentes do SQLite e valide a restauração. Configure limites no proxy e não publique o arquivo do banco nem habilite cache compartilhado para a API administrativa.

Para obter o código inicial, consulte `docker compose logs droptracker` em um terminal privado. Não envie os logs de inicialização a destinos públicos antes de concluir a configuração.

## API Administrativa

O prefixo é `/admin/api/`. Escreva JSON com `Content-Type: application/json` quando houver corpo; gravações validam o cabeçalho `Origin`. Em HTTP local, `127.0.0.1`, `localhost` e `[::1]` são aliases aceitos somente na porta configurada. Em produção HTTPS, a origem continua exata. Sessões têm TTL de oito horas; o cookie é HttpOnly, SameSite Strict e Secure em HTTPS. Logout e mudanças de privilégios revogam sessões, e o backend verifica o perfil a cada chamada. O login tem limite global por processo; use também limitação por origem no proxy.

| Método e caminho | Perfil mínimo | Comportamento |
| --- | --- | --- |
| `GET /setup` | Público | Informa `{required,expired}` sem retornar o código |
| `POST /setup` | Código de uso único | Recebe `{name,email,password,code}` e cria o primeiro administrador; `409` quando já configurado e `410` quando o código expira |
| `POST /login` | Público | Recebe `{email,password}` e cria a sessão |
| `GET /session`, `POST /logout` | Leitor | Verifica ou encerra a sessão |
| `GET /overview?days=7` | Leitor | Indicadores, distribuição, séries e última resposta observada |
| `GET /exceptions` | Leitor | Lista paginada e contadores de falhas de entrega, falhas de consulta, falhas de e-mail e rastreios sem movimentação. `staleDays` (`1..90`) usa a data do último evento conhecido, não a da última consulta. |
| `GET /tracking` | Leitor | `q`, `status`, `days`, `sort=oldest\|code`, `page` |
| `GET /tracking/{code}` | Leitor | Resumo armazenado e eventos |
| `POST /tracking/{code}/refresh` | Operador | Consulta Cainiao e registra resultado; não exige código previamente observado |
| `GET /public-links` | Leitor | Lista paginada de links públicos filtrável por `code`, `watchId` e `scope=standalone` (somente links avulsos) |
| `POST /public-links` | Operador | Gera ou rotaciona link público (`/t/{token}`) com `{code,watchId?,ttlDays?,rotate?}` |
| `POST /public-links/{id}/revoke` | Operador | Revoga imediatamente um link público |
| `GET /customers`, `GET /customers/{id}` | Operador | Cadastro, pesquisa `q`, paginação `page` e atividade |
| `POST /customers`, `PATCH /customers/{id}` | Operador | Cria com `{name,email,store}` ou altera `{active}` |
| `POST /import/preview`, `POST /import/commit` | Operador | Pré-visualiza e importa em lote (`{csv}`, até 1 MiB / 1.000 linhas) com deduplicação atômica |
| `GET /customers/{id}/tracking` | Operador | Lista vínculos, os últimos 30 avisos (com `id`) e a configuração não sensível do monitoramento |
| `POST /customers/{id}/tracking` | Operador | Vincula `{code}`; até 100 códigos distintos por cliente |
| `PATCH /customers/{id}/tracking/{code}` | Operador | Pausa ou retoma avisos com `{enabled}` |
| `DELETE /customers/{id}/tracking/{code}` | Operador | Cancela avisos pendentes e remove o vínculo, mantendo o histórico |
| `POST /mail/{id}/retry` | Operador | Reagenda envio SMTP para aviso em estado `failed` de cliente ativo e vínculo habilitado |
| `GET /logs` | Operador | Filtros `days`, `type=audit\|request\|error`, `origin=admin\|public`, `status`, `page` |
| `GET /settings` | Leitor | Preferências, marca da loja e parâmetros efetivos, sem segredos |
| `PATCH /settings` | Administrador | Recebe `{refresh?,storeName?,autoPublicLink?}` (`refresh` em `0`, `30`, `60` ou `300`) |
| `POST /settings/smtp-test` | Administrador | Envia e-mail de teste SMTP para `{to}` e registra auditoria (`smtp_test`) |
| `GET /administrators`, `POST /administrators` | Administrador | Lista com `page` ou cria com `{name,email,role,password}` |
| `PATCH /administrators/{id}` | Administrador | Recebe `{role,active,password?}` e revoga sessões da conta. Não permite alterar a própria conta. |

Os perfis são `viewer`, `operator` e `owner`. As listas retornam `{items,total,page,size}` e usam 15 registros por página. Os filtros por período aceitam 1, 7, 30 ou 90 dias de calendário UTC, incluindo hoje. Os timestamps administrativos são Unix em segundos; eventos da Cainiao mantêm seu contrato original. Erros retornam `{erro}` nas respostas tratadas. Falhas de autenticação usam `401`, falta de permissão ou origem incompatível `403`, e conflitos de cadastro `409`.

## Escopo dos Dados

- Não há dados retroativos nem dados demonstrativos. Os códigos observados representam consultas registradas, não a carteira inteira de uma loja. A distribuição usa o último status registrado de cada código consultado no período; o gráfico de novos códigos usa a primeira observação ainda retida. A listagem é a de códigos observados localmente.
- A atualização manual consulta a Cainiao uma vez. A atualização automática do painel somente recarrega indicadores. O monitoramento em segundo plano segue um intervalo independente e se aplica apenas a códigos vinculados manualmente.
- O cadastro de clientes é administrativo, sem autenticação de clientes, concessão de acesso à API ou isolamento multi-tenant. O status não interfere na rota pública.
- A telemetria pública é assíncrona e de melhor esforço. A fila é limitada; observações descartadas são informadas em contador por processo. Resumos públicos maiores que 256 KiB não são persistidos, mas a resposta pública é mantida. Consultas HTTP canceladas não contam como respostas. Logs estruturados não incluem corpos, códigos de rastreio, tokens, senhas, URLs externas ou mensagens brutas do provedor.
- Disponibilidade histórica, inventário de incidentes, cota total do provedor e saída genérica do processo não fazem parte dos dados coletados. O painel mostra a última resposta observada, erros e limites HTTP 429, sem estimar uptime.
- Requisições e resumos expiram após 90 dias; a auditoria administrativa não é podada automaticamente. Defina uma política de retenção e proteção de backups para os dados da sua operação. O armazenamento de resumos inclui o código e campos apresentados pela API pública; trate o banco como dado restrito.

## Avisos por e-mail

Abra **Clientes e contas → cliente → Rastreamentos vinculados** e informe um código. Os vínculos podem ser salvos sem SMTP, mas o monitoramento só roda com SMTP configurado. Use o e-mail transacional do cliente e verifique a finalidade e política de privacidade da sua operação.

| Variável de ambiente | Finalidade |
| --- | --- |
| `SMTP_HOST` | Host do relay. Se ausente, desabilita o monitoramento e o envio. |
| `SMTP_TLS` | `starttls` (padrão) ou `implicit`. Não há modo sem TLS. |
| `SMTP_PORT` | Padrão `587` para STARTTLS ou `465` para TLS implícito. |
| `SMTP_FROM` | Endereço remetente autorizado pelo relay. |
| `SMTP_USERNAME`, `SMTP_PASSWORD` | Autenticação SMTP PLAIN sobre TLS; informe ambos ou nenhum. |
| `TRACKING_WATCH_INTERVAL` | Intervalo por código, de `1m` a `24h`; padrão `2h`. |
| `PUBLIC_BASE_URL` | Origem pública opcional (`http(s)://host[:port]`) usada nos links `/t/{token}`; se vazia, usa `ADMIN_ORIGIN`. |

## Página pública (`/t/{token}`)

Tokens opacos de 24 bytes (`base64.RawURLEncoding`) expõem uma página HTML estática somente leitura para o cliente final, sem JavaScript e com `Content-Security-Policy` restritiva. A rota lê exclusivamente o SQLite local (nunca dispara consulta externa à Cainiao), força `customerView` independentemente de `STATUS_MODE` e exibe apenas o nome da loja, código, status padronizado e marcos confirmados — sem e-mail, nome do cliente ou dados internos de roteamento. Links expirados, revogados ou inexistentes retornam HTTP 404 neutro.

Passe essas variáveis ao processo Go; no Compose, configure-as no ambiente do comando. Injete `SMTP_PASSWORD` a partir de um gerenciador de segredos. Reinicie o serviço após alterações. Configure SPF, DKIM e DMARC de acordo com o provedor de envio. Credenciais e mensagens brutas do relay não são expostas ao painel.

- A primeira leitura com status reconhecido estabelece a referência. Mudar de status gera um aviso; repetir a leitura ou receber status desconhecido não gera e-mail. A entrega concluída encerra as consultas automáticas. O worker consulta um código por ciclo, compartilha consultas simultaneamente devidas para o mesmo código e recua por cinco minutos se a Cainiao retornar HTTP 429.
- Pausar, desvincular ou desativar o cliente cancela avisos pendentes. Uma mensagem que já esteja em transmissão pode ainda ser aceita. Reativar ou retomar estabelece uma nova referência, sem enviar as mudanças ocorridas durante a pausa.
- A fila no SQLite sobrevive a reinícios. Falhas são tentadas até quatro vezes, com espera crescente de 1, 2 e 4 minutos. O histórico é retido por 90 dias. O resultado **Aceito pelo SMTP** não comprova entrega na caixa de entrada; não há processamento de devoluções ou bounces. Existe risco de duplicação se o processo cair depois da aceitação SMTP e antes de registrar o resultado.
- Para homologar, use um relay e destinatário de teste: vincule o código, observe a primeira leitura sem e-mail e confira o aviso após uma mudança de status real. Os testes automatizados usam respostas controladas do provedor e do transporte de e-mail.

Para análise competitiva e prioridades de produto, consulte [Estratégia de produto](product-roadmap.md).

## Verificação

```sh
go test -race ./...
go vet ./...
go build -o /tmp/droptracker ./backend/
npm --prefix admin run build
npm --prefix admin test
docker compose config -q
ADMIN_ORIGIN=https://painel.example.com PUBLIC_BASE_URL=https://rastreio.example.com docker compose config -q
```
