# Changelog

## 0.15.4-dev (em desenvolvimento)

Groq cabe no limite, o pool de chaves espera em vez de desistir, e os modelos grátis se atualizam sozinhos.

- **Groq para de estourar o limite de entrada.** O primeiro pedido num projeto quase vazio tinha 6433 tokens, contra um teto de 8000 por minuto; o primeiro arquivo lido já passava. Provedor com teto de até 12k tokens por pedido agora recebe prompt curto, quatro ferramentas e o histórico cortado para caber: o mesmo pedido caiu para 1908. A conversa inteira continua salva para quando outro modelo assumir.
- **A estimativa conta os schemas das ferramentas.** Ela dizia 3379 onde a Groq contava 6433.
- **O pool espera a chave que volta primeiro.** Uma chave recusada encerrava o turno mesmo com as outras a segundos de liberar. Saída reservada e não usada também deixa de ocupar a chave.
- **Modelo lotado não derruba a chave.** O 429 "rate-limited upstream" do OpenRouter e do Kilo esfria só aquele modelo.
- **Catálogo de modelos grátis automático.** O CI aplica uma prova de agente a cada 6 h e commita `catalog/free-models.json`; o jazz instalado baixa o arquivo uma vez por dia, ou quando um modelo some. `jazz omni update` baixa na hora. `JAZZ_NO_UPDATE_CHECK=1` desliga.
- **`nemotron-3-ultra` saiu.** Respondia 404 no Kilo, no OpenRouter e na NVIDIA em 25/12/2026. Config que salvou esse padrão migra sozinha.
- **SambaNova e Vercel saem do rodízio grátis:** passaram a exigir cartão cadastrado.
- O Jazz ajusta a reserva de saída ao limite do modelo. Um pedido curto com 16 mil tokens de saída configurados volta a funcionar na Groq.
- A seleção de chave considera o tamanho do pedido e o saldo de cada chave. A Groq informa a cota diária nos cabeçalhos da resposta.
- `jazz doctor --pool groq` testa as chaves em ordem. Respostas vazias falham no diagnóstico. Uma chave que volta a funcionar recupera seu lugar sem apagar as cotas das outras.

## 0.15.3 — 2026-12-09

Interop real com clientes ACP e correção do CI Windows.

- **`session/new` tolera `mcpServers` do cliente.** OpenBot sempre injeta seus servidores MCP na criação da sessão; recusar com erro matava o agente antes do primeiro turno — jazz nunca respondia. O handshake já anuncia `mcpCapabilities` false; agora a sessão ignora o que não pode atender e segue. Provado de ponta a ponta: agente jazz (ACP) criado no OpenBot respondeu em 4s.
- **Harness de teste ACP portátil.** Os filhos fake eram scripts `#!/bin/sh` e quebravam o CI Windows ("not a valid Win32 application"); viraram re-exec do próprio binário de teste com cenário selecionado por env.

## 0.15.2 — 2026-12-08


Conformidade do ACP no session/load e uma poda no catálogo.

- **`session/load` agora replaya o histórico como manda a especificação.** A primeira fatia restaurava apenas o id interno da sessão; clientes ACP (OpenBot, Zed) precisam receber a conversa de volta em notificações `session/update` antes da resposta — mensagens de usuário/assistente como chunks e tool calls em estado final, com `rawInput`/`rawOutput` e conteúdo truncado em 64 KiB. Sem isso o cliente reabria a sessão muda.
- **Catálogo gemini.** Saiu `gemini/gemini-2.5-pro`, confirmado 404 (aposentado) em probe ao vivo; `gemini-3.6-flash` e `gemini-3.5-flash-lite` seguem vivos e o 503 do `gemini-3.8-flash` é demanda temporária, não morte.

## 0.15.1 — 2026-12-08


DNS real no Android/Termux e a primeira fatia do servidor ACP para clientes externos.

- **Termux passa a resolver DNS pelo Android.** Binários Go puros não acham `/etc/resolv.conf` no Android e caíam em loopback (`[::1]:53`), fazendo todo provedor parecer morto. Em Android 10+ o jazz agora fala com o `dnsproxyd` do sistema, preservando DNS da rede, VPN e Private DNS. Validado no Samsung A22 no contexto real do Termux: `doctor` voltou a alcançar o Kilo e os modelos `nemotron-3-ultra`/`nemotron-3.5-lightning` responderam com `--strict-model`, sem `proot`, `LD_PRELOAD` ou proxy DNS improvisado.
- **Novo `jazz acp`.** Servidor Agent Client Protocol v1 em stdin/stdout para OpenBot, Zed e clientes compatíveis: `initialize`, `session/new`, `session/load`, `session/prompt` com streaming de texto/ferramentas, `session/cancel` e `session/request_permission`. Cada prompt roda pelo mesmo motor auditável do `jazz -p`; a continuação da conversa retoma a sessão interna do jazz.
- **Aprovação machine-to-machine sem abrir yolo.** O filho ACP roda em modo ask e encaminha a decisão ao cliente; EOF, cancelamento ou resposta inválida negam. Aprovações persistem pelas regras já existentes do jazz, sem contorno novo para pasta não confiável.
- **Interop medida.** O cliente oficial `@agentclientprotocol/sdk` 1.9.0 — a versão embutida no OpenBot 0.81.3 — completou handshake, prompt offline e tool call contra `jazz acp` (`stopReason=end_turn`). A primeira fatia rejeita explicitamente `additionalDirectories` e MCP servers enviados pelo cliente em vez de ignorá-los.
- **Catálogo free.** Saiu `openrouter/cohere/north-mini-code:free`, confirmado 404 no smoke linux/386.

## 0.15.0 — 2026-12-08

Pool de chaves por provedor, catálogo keyless ressincronizado com o que responde hoje e monitoramento que fecha o próprio alerta.

- **Pool de chaves por provedor.** `jazz key` aceita lote separado por linha/vírgula/ponto-e-vírgula/espaço; cota, recusa 401/403 e rotação passam a ser por chave, sem derrubar o provedor inteiro quando uma chave morre. Um turno pode tentar a próxima chave do pool na mesma requisição, e segredos do pool entram no scrub de saída/auditoria.
- **Entrada de chave em lote sem corte prático.** A leitura oculta aceita milhares de chaves até 16 MiB e erro explícito no estouro, em vez do truncamento silencioso antigo.
- **Default keyless sai dos modelos mortos.** Probe ao vivo em 08/12/2026 confirmou `cohere/north-mini-code:free` e `reflection/beam-free` removidos pelo Kilo (404). O novo padrão é `kilo/nvidia/nemotron-3-ultra-550b-a55b:free`, com `nemotron-3.5-lightning:free` e `openrouter/free` como reservas; configs salvas com defaults aposentados migram sem reescrever escolha manual.
- **Documentação sincronizada.** README em português e inglês passam a citar o default real em vez do Laguna morto.
- **Healthcheck free com ciclo fechado.** O workflow diário que abre/atualiza issue quando um modelo free vira 404 agora também comenta e fecha a issue quando `jazz omni health` volta a passar.
- **Portão offline isolado de verdade.** `eval offline --gate` roda com cache XDG limpo no gate e no CI: um `XDG_CACHE_HOME` da máquina hospedeira não vira cache read-only dentro do sandbox nem derruba tarefas de Go por acidente de ambiente.

## 0.14.1 — 2026-11-18

Correções sobre a 0.14.0, e o que os modelos pequenos e grátis precisavam para terminar o turno direito.

- Anthropic: o 400 de `signature` em bloco de `thinking` preso a outra conversa (retomada, compactação) deixa de travar a sessão: a requisição é reenviada uma vez pedindo para a API descartar os blocos, e as seguintes já saem assim.
- Saída do shell usa contadores de 64 bits, inclusive a janela do marcador, para não estourar em linux/386.
- Cache de nomes valida comprimentos antes de converter/slicar: um `.idx` inválido vira cache miss.
- Falha de gravação da sessão preserva a posição, interrompe ferramentas e aparece como erro; não anuncia retomada salva.
- OAuth exige lock antes de renovar token; `/logout` só confirma depois de remover a credencial com sucesso.
- Comparação de diretórios e seleção de linhas perguntam pelos argumentos faltantes antes de executar; respostas completam a tarefa.
- Extração aceita padrão nomeado entre aspas. Avaliação usa a versão em execução, rejeita seleção desconhecida e falha quando um caso não cumpre a expectativa (salvo `--gate` explícito).
- `--ask-stdin` reserva a entrada para as respostas, sem anexá-las ao prompt; perguntas consecutivas preservam as linhas já lidas no buffer. Combinar com `--stdin`/`-` é erro de uso.
- Fixtures corrigidas: dono de arquivo não é processo com arquivo aberto; filtro de permissão recebe arquivo com modo conferido independentemente do umask. Conjuntos cegos permanecem intactos.
- Testes de terminal independem do ambiente; testes de procfs conferem indisponibilidade no macOS; helpers compartilhados permitem compilar a suíte Windows.
- Turno perto do teto de tokens/custo (`max_turn_tokens`, `max_turn_cost`) faz uma última requisição sem ferramentas e termina com resposta, em vez de parar mudo; subagente no teto devolve relatório em vez de "without a report". O teto não afrouxa: o turno para uma requisição antes.
- MCP com mais de 40 tools: a requisição leva só `mcp_find` e as tools já carregadas (busca por palavra-chave ou chamada pelo nome carregam o schema), no pai e nos subagentes. Até 40 tools nada muda; permissões e a checagem de rug-pull seguem iguais.
- Modelo com janela de contexto até 8.192 tokens recebe um prompt de sistema curto e só `read`/`write`/`edit`/`bash` (19 KB → 5,6 KB na primeira requisição); instruções de projeto acima de 2 KB viram um aviso para ler o arquivo. Acima de 8.192 nada muda.
- `bash` com `sandbox:false` recusado (sem aprovação, ou no `-p`) orienta o modelo a repetir o mesmo comando dentro do sandbox, em vez de "não tente de novo", e não conta como tentativa bloqueada que encerra o turno. A pergunta continua igual, também no yolo. No `-p` o aviso aponta `--allow-unsandboxed` em vez de `--yolo`. Medido no d610 com `glm-4.7-flash` na tarefa `12-py-flag-cli`: antes 3 recusas e turno encerrado como `denied` (rc 5); depois 4 recusas, comandos refeitos no sandbox, `done` (rc 0).
- Guarda de testes: árvore oculta de ferramenta (`~/.cargo`, `.yarn/cache`, `.local`) não entra mais na foto do início do turno, então uma limpeza de cache não é "desfeita" com arquivos de teste e CI regravados. Com o jazz aberto no home, a foto parte do projeto onde o shell está (raiz do git, ou o diretório atual), e não do que vier primeiro em ordem alfabética sob `~`; `.github` e `.circleci` do projeto seguem protegidos.

## 0.14.0 — 2026-11-16

O modelo que você escolhe é o que responde, o `sudo` funciona com sandbox, ação crítica vira pergunta, e
online o modelo é dono do turno: o offline passa a ajudar em vez de responder no lugar dele.

### Modelo e provedores

- **`-m` é contrato.** `-m`, `/model` ou um `model` no config fixam o modelo: a cadeia é ele mais o
  `fallback` que você configurou, sem cadeia grátis implícita, sem reordenar por placar ou juiz. Modelo em
  cota não some da lista: o jazz avisa e tenta assim mesmo. Se ele falha, o interativo pergunta "usar X
  neste turno?" (sim / sempre nesta sessão / não) e o `-p` sai com código 75, dizendo o modelo, a causa e o
  que fazer, sem cair escondido em outro modelo. `fallback_on_pinned: auto` troca sozinho (avisando),
  `off` nunca troca; `--strict-model` (ou `JAZZ_STRICT_MODEL=1`) usa só o `-m`.
- **Mudança de comportamento:** um `model` no config agora é pin. Quem quer o comportamento antigo põe um
  `fallback` ou `fallback_on_pinned: auto`. Config apontando para um modelo aposentado passa a falhar com
  essa mensagem em vez de trocar calado.
- Sem pin, quando o modelo pedido sai da cadeia ou outro modelo responde no lugar, o jazz diz.
- Chave recusada (401/403) não joga o jazz no modo offline: a rede está de pé, ele passa para o próximo
  candidato e diz `/key`. 403 sem cara de chave inválida (plano, região) tira só aquele modelo por 6 h.
- Um classificador só para erro de provedor. Modelo aposentado (410, "end of life") sai do rodízio até o
  provedor voltar a listá-lo (ou `jazz omni reset`); chave recusada vale para aquela chave; tool call que o
  provedor recusou nunca é "falha de rede", nem quando chega no meio do stream.
- Nenhuma mensagem de erro mostra JSON cru do provedor (inclui o formato em array do Gemini).
- Cota grátis anônima do Kilo acabou: a mensagem diz quando volta e como seguir agora (salvar a chave com
  `/key` e escolher um modelo dela com `/model`).
- O estado de cada candidato é relido antes de cada pedido: morto, grande demais para o modelo ou esfriando
  é pulado enquanto houver outro; 429 de cota esfria o provedor inteiro; com tudo fora, sai no máximo um
  pedido. Espera entre tentativas tem teto por modelo (30 s no interativo, 120 s no `-p`) e a linha de
  retry é em português.
- Presets: saíram os modelos da NVIDIA que o provedor removeu; o padrão da NVIDIA é o
  `nemotron-3-ultra-550b-a55b`. Gemini flash saiu do tier de código; Groq saiu da cadeia implícita do
  agente principal.

### Sudo, sistema e consentimento

- **`sudo` sai do sandbox.** Com sandbox ativo, comando com `sudo` roda no host: `sudo -n` quando não
  precisa de senha, senão o jazz pede a senha **mascarada no terminal**. A senha fica só na memória, é
  pedida de novo se o sudo recusar e vira `[REDACTED]` em saída de ferramenta, eventos e auditoria.
- **Mudança de comportamento:** senha colada no chat continua apagada do texto, mas não é mais usada, e o
  jazz avisa para não colar. No `-p`, use `JAZZ_SUDO_PASS`, `sudo -v` ou NOPASSWD.
- Senha dentro do próprio comando (`sudo -S`, `SUDO_ASKPASS`, `su` lendo de pipe) é recusada em todo modo.
- `sudo` que leria segredo (`~/.ssh`, `/etc/shadow`, caminhos ocultos do sandbox) nunca roda como root no
  host, nem em `--yolo`.
- Escrita aprovada em arquivo de sistema que dá permissão negada vai como root pelo host, com cópia do
  original em `~/.local/state/jazz/sysbak` antes (cópia de arquivo de segredo fica com dono root).
- **Ação crítica vira pergunta** no interativo, com o motivo e como desfazer; "sempre" lembra o binário ou
  o arquivo, nunca a classe inteira. Ação desproporcional numa tarefa de contêiner pergunta sempre. O `-p`
  continua recusando.
- "não pode usar sudo, mas pode mexer no wifi" não concede root; "sem sudo" dito depois revoga.
- Leitura: `>/dev/null`, `2>&1` e metacaractere entre aspas não impedem um comando de ser só leitura;
  diagnósticos (`dmesg`, `ip`, `iw`, `lsmod`, `journalctl`, `systemctl status`, `ss`…) contam como leitura
  só com subcomando de leitura. `env`, `printenv` e `export` sem argumento passam a pedir confirmação.
- `2>&1` e `>/dev/null` não são mais lidos como nome de pacote no guarda de instalação.
- Sandbox: o temporário privado é recriado antes de cada comando; o shell não morre quando
  `/tmp/jazz-sbx-*` some.
- As mensagens de bloqueio não mandam mais o modelo dizer "rode você mesmo" nem sugerir `--yolo`: ele pede
  aprovação com o comando.
- `sudo sh -c '… > /etc/…'`, `bash -ec`, `su -c` e `busybox sh -c`: o script de dentro é julgado também, e
  escrita em sistema vira CRÍTICO como o comando direto.
- Mensagem que é só `sudo <senha>` (resposta a "qual a senha?") tem a senha tirada antes de ir pro modelo;
  `sudo reboot`, `sudo apt update` e outros comandos continuam intactos. Corrigido: `sudo apt update` era
  lido como "usuário apt, senha update" e o modelo recebia `sudo apt <credencial-recebida>`.

### Online e offline juntos

- **Online, o modelo responde.** O cérebro offline não segura mais frase de conversa ("ta ligado no wifi?",
  "status", "o que mudou"). Só uma linha de comando literal de lista fechada e só leitura (`git status`,
  `uptime`, `df`, `docker ps`…) roda sem o modelo; Enter vazio ou `/m` manda pro modelo. Menu online só
  com "menu".
- O resultado do offline chega ao modelo como dados (`<offline-data>`, com segredo redigido) e só quando o
  pedido seguinte se refere a ele.
- **Provedor caiu (cota, 5xx, sem rede):** se nenhuma ferramenta rodou no turno, o cérebro responde o que
  dá só com leitura e avisa "respondi offline"; o que ele não resolve fica guardado e só é reenviado com
  Enter vazio. Se o provedor caiu no meio do trabalho, o jazz mostra em português o que já foi feito
  (arquivos, última verificação) e Enter vazio manda "continua" — nunca repete o pedido. No `-p`, o
  offline assume o comando literal em 429/5xx.
- Ferramenta `fact`: o modelo pode pedir as checagens só leitura do jazz (git, carga, discos, interfaces,
  teste de rede real) e recebe a evidência em JSON. Recusa arquivo de credencial.
- `net_status` não diz mais "offline" sem testar a rede.
- Plano reaproveitado e lição só entram com termos em comum de verdade; "verificado" exige build/teste ou
  sonda de um arquivo que o turno mudou; resposta que admite falha não grava plano; palavrão não é termo de
  busca; literais de `sed`/`echo` não ficam no cache. Na primeira carga, o cache de planos de cada projeto
  é limpo dos planos que não seguem essas regras (com backup `.pre-0.14.bak`).
- Mapa de API e índice de nomes só com projeto de verdade e nome parecido de verdade.

### Agente

- Exploração não é mais recusada por orçamento; fica uma nota curta. Tarefa de sysadmin e conversa não
  ganham teto de código nem lembrete.
- Resposta em português do Brasil, como um colega: sem template de relatório, sem "Não verificado:" nem
  "Nenhuma alteração". Lembretes do laço em português e sem repetir a mesma nota.
- Argumento de ferramenta torto é consertado antes do portão de permissão (comando em argv, chave com
  lixo): o portão vê exatamente o que vai rodar. `bash {}` é refeito uma vez; a mesma chamada inválida
  repetida não roda.
- "oi" sem tarefa pendente vai pela pista curta.
- Checkpoint não varre `$HOME` nem `/`; "arquivos demais" fica lembrado por 48 h e o `/undo` diz o motivo.
- O relógio da execução vai no fim do último resultado de ferramenta, não como mensagem do usuário.
- **Não aceita "pronto" com teste vermelho.** Se o último teste depois da edição falhou (mesmo com o exit
  escondido por `| tail`), o modelo ouve isso uma vez antes de responder. Se ele só rodou um teste estreito,
  o jazz roda a suíte completa do projeto antes de aceitar (teto de 3 min, nunca perto do `--timeout`) e
  devolve as falhas. Falha que já existia antes pode ficar, mas tem que ser dita. `JAZZ_SUITE_GUARD=off`
  desliga.
- **Teste antigo reescrito não passa batido.** Se o modelo mudou um teste que já existia, o jazz roda a versão
  original dele contra o código novo, numa cópia do projeto, e devolve o que quebrou: comportamento que o
  teste antigo garante continua valendo, a não ser que o pedido mude isso.
- **Revisão automática de pedido em lista.** Pedido com 3 ou mais requisitos (itens com `-` ou numerados) que
  mexeu em código ganha, antes do "pronto", um revisor de contexto limpo que confere item por item (entrada
  inválida, padrão, ordem, formato), com ou sem git. Mudança pequena (até 16 KB de código) é revisada numa
  chamada só, com os arquivos no pedido; maior vai pra um subagente. Achados voltam pro modelo uma vez.
  `JAZZ_REVIEW_GUARD=off` desliga.
- Extract que esqueceu uma função auxiliar: função com o mesmo nome em 2+ módulos que já importam do módulo
  novo conta como cópia.
- Extract que junta cópias que eram diferentes (um módulo arredondava de um jeito, outro de outro): o modelo
  vê as versões antigas lado a lado e tem que manter o comportamento de cada módulo.
- Ideias portadas do Hermes Agent:
  - teste atrás de pipe (`go test | tail`) não conta mais como verde: o exit 0 é do `tail`, e o resultado
    do bash diz isso ao modelo;
  - o resultado do bash explica o exit code quando importa: `grep`/`diff` com 1 não é erro, 137 é falta de
    memória, 127 é comando inexistente (`python` → `python3`), módulo ausente, permissão;
  - resposta que termina anunciando o próximo passo ("agora vou rodar os testes.") sem chamar ferramenta
    volta pro modelo fazer (até 2 vezes por turno).
  - sem modelo fixado, um modelo que continua vazio depois das repetições sai da frente e o próximo da
    cadeia responde;
  - o ambiente que o modelo recebe já diz o comando de teste do projeto, então ele não gasta passos
    descobrindo;
  - compactação mais robusta: saída antiga de ferramenta é podada antes do resumo (chamada menor e mais
    barata); as mensagens do usuário (literais) e os arquivos mexidos entram no resumo sem depender do
    modelo; estouro de contexto vira resumo automático em vez de descartar o histórico; depois de compactar,
    o lembrete diz que as ferramentas continuam ativas;
  - servidor rodado em primeiro plano (`python3 -m http.server`, `npm run dev`, `uvicorn`, `docker compose up`
    sem `-d`) vira job em segundo plano na hora, em vez de travar o shell até o timeout; `ping` sem `-c`,
    `tail -f`, `journalctl -f` e `watch` voltam pro modelo com a forma que termina;
  - a mesma chamada com o mesmo resultado grande (≥ 512 caracteres) não repete a saída: vai uma referência
    curta com a primeira e a última linha, poupando a janela;
  - edit que não acha o texto por causa da indentação (espaços onde o arquivo tem tab, outro nível de
    aninhamento) casa linha a linha ignorando a indentação, se o trecho for único, e reindenta a troca no
    padrão do arquivo, avisando o modelo.
- A guarda de conclusão (cópia que sobrou num extract, símbolo que devia sumir) dá duas voltas; a segunda
  diz exatamente como resolver.
- Resposta vazia do provedor (só raciocínio, nenhum texto) é repetida três vezes em silêncio (pausa de 3 s, 12 s e 27 s); se continuar
  vazia, o modelo é lembrado uma vez e, sem nada feito, vira erro claro em vez de "pronto" mudo. Pedido de
  mudança que só leu arquivos e ficou mudo também é erro ("parou no meio"), não "done".

### Achados do QA no binário (provedor falso)

- Falha antiga na suíte, provada pelo modelo ("a falha é anterior à minha mudança", "já falha no HEAD"), não reprova mais
  a tarefa com erro 9. No `-p`, bloqueio por credencial não sugere mais `--yolo`: nenhuma flag libera segredo.

- Caixa de aprovação de comando: uma letra que aprova ("s", "y", "a", "1", "2") só vale se nenhuma outra tecla vier
  logo atrás — uma frase digitada que começa com "s" vira texto pro agente, nunca aprova um comando. Negar e
  instruir ("n", "e") seguem imediatos.
- Recusar a confiança na pasta também tira o yolo do isolamento de processos (o sandbox volta a ter os seus).

- `--allow-tools 'Bash(sudo apt-get:*)'`, que o `-p` sugeria, agora libera esse sudo (regra que nomeia o
  comando, como `Bash(modprobe:*)`); a regra genérica `bash`, sudo que lê segredo e sudo de comando
  perigoso continuam perguntando. O `-p` só sugere `--allow-tools` quando a regra de fato libera.
- "tenta com <senha> no sudo" sai do texto antes do modelo e da sessão.
- `jazz --offline -p whoami` roda `whoami` (antes respondia o perfil da máquina), como no online.
- Com `-m` sem fallback, a abertura não promete "fila de reserva"; `--strict-model` não diz que "nenhum
  outro modelo está disponível"; cota que volta amanhã aparece como "amanhã 21:00"; no `-p` o remédio é
  `-m provedor/modelo`, não `/model`.
- Busca de links no macOS: o nome do link não vira o nome do alvo quando a pasta passa por `/var`.
- `-p` não perde mais a resposta final quando uma verificação reabre o turno depois dela (checklist de
  qualidade, revisão automática, `--verifier`, `--until`, lembrete de todo/verificação/ação inventada/
  parada no meio, hook Stop): a resposta original sai no stdout (e no `text` do json), seguida da réplica
  sob "Depois da verificação final:" quando ela acrescenta algo; esses lembretes pedem ao modelo uma
  resposta final completa ao pedido do usuário, não ao revisor.
- Pedido de resumo sem "?" ("me fala o que vc corrigiu", "resume o que mudou", "lista o que você fez")
  depois de trabalho com ferramentas não dispara mais o lembrete de ação inventada; pedido que manda
  fazer algo ("corrige o que vc fez") continua cobrado.
- O aviso "pasta não confiável: comandos bash ... ficam bloqueados" do `-p` só aparece quando é verdade:
  não com `--yolo` nem com `--allow-tools`.
- `--debug` não deixa mais um `<ts>.fatal.txt` vazio ao lado de cada log: some na saída normal, e os
  vazios de execuções que já acabaram são limpos; só fica o que tem um erro fatal.
- `jazz skill install …/tree/<ref>/<pasta>` baixa só aquela pasta (clone parcial + sparse checkout; git ou
  servidor sem suporte cai no clone raso inteiro) e clona na pasta de dados do jazz, não no `/tmp` (no D610
  é tmpfs de 1 GB na RAM). Mostra "baixando github.com/dono/repo (subpasta …)"; Ctrl+C, SIGTERM ou
  terminal fechado cancelam o git e apagam o clone; sobra de um jazz morto é varrida depois. Repo errado
  ou privado diz "repositório não encontrado ou privado: …" em vez do erro de usuário do git; branch que
  não existe é dita pelo nome. Skill instalada pelo chat avisa o modelo que foi instalada agora, a pedido
  do usuário, e ele não diz mais que "já estava instalada".
- **Recusar a confiança da pasta agora põe a sessão em ask de verdade.** "3. Não, modo ask" ou Esc
  dizia modo ask, mas a sessão seguia no modo da configuração (yolo) e rodava comandos sem perguntar.
  Agora a recusa vale como ask nesta sessão, também por cima de um yolo da configuração global ou da
  flag, e o rodapé mostra ask; `/trust` depois devolve o modo de antes.
- **A pergunta de confiança da abertura não pega mais a primeira letra de uma mensagem.** "sim oi"
  digitado depois de uma pausa escolhia "Sim, confiar" pelo "s" e mandava "im oi" pro agente. Agora
  uma letra só responde se nenhuma tecla vier logo depois; o texto digitado fica inteiro no editor,
  sem ser enviado ("↳ no editor: …" acima da caixa).
- Texto digitado antes de uma confirmação aparecer é mostrado como "digitando", numa linha só com o
  resto digitado na caixa (antes dizia "na fila" sem estar na fila); na caixa de confiança a dica diz
  "vai pro editor, sem enviar" em vez de "enter manda pro agente"; o modo shell (`!cmd`) não mostra
  mais "! !" na caixa de entrada.
- Checklist de qualidade: o item "lógica nova sem teste ... ou diga qual teste existente cobre" aceita a
  resposta que nomeia um arquivo de teste ou função de teste que existe no projeto (um nome que não existe
  continua reprovando); bugfix correto não termina mais em `quality_failed` (exit 9) por ter seguido o
  convite.
- Quando a verificação reabre o turno e ele termina reprovado (`quality_failed` …), o `-p` imprime a
  resposta original seguida da réplica, mesmo que a réplica seja longa.
- Projeto Python com testes estilo pytest (`def test_*` solto, `import pytest`, fixtures como `tmp_path`)
  e sem `pytest.ini`/`conftest.py`: o comando de teste detectado é `python3 -m pytest -q` quando o pytest
  está instalado (checagem feita uma vez, de uma pasta vazia); sem pytest continua `python3 -m unittest`,
  e o ambiente avisa o modelo que os testes parecem pytest e que ele não deve reescrevê-los em unittest.
- **`fact`/`script disk_usage` da home mascarada não sai mais como número real.** Com o sandbox escondendo
  `$HOME`, medir `~` (ou `/`, ou uma pasta da home fora do projeto) media o tmpfs de 1 GB e voltava com
  confiança 1.00 — o modelo dizia "sua home ocupa 992 MB" para uma home de 3,1 GB. Agora o resultado vem
  `partial`, confiança 0.20 e o aviso "home mascarada pelo sandbox: números parciais; para medir de verdade
  rode com sandbox:false (pede aprovação)". Todo script (e o `fact`) diz que rodou dentro do sandbox — o
  modelo afirmava que a checagem não tinha rodado lá.
- **Sair do sandbox nunca lê segredo.** `bash sandbox:false` que lê credencial (`~/.ssh/id_*`,
  `~/.aws/credentials`, `auth.json` do jazz, chaveiro: `security find-generic-password`, `secret-tool
  lookup`, `gpg --export-secret-keys` …) é recusado em todo modo — yolo, `--allow-unsandboxed`,
  `JAZZ_ALLOW_UNSANDBOXED=1` ou um "sim" — antes e dentro da ferramenta. A recusa diz que nenhuma flag
  libera isso; o modelo sugeria `--allow-unsandboxed` para imprimir a chave privada.

### Achados do QA na TUI (Dell)

- Texto que você está digitando quando uma confirmação aparece não some mais: as letras viram texto
  (nunca escolhem opção), aparecem na caixa como "digitando: …", e o Enter que termina a linha manda a
  frase inteira pro agente em vez de responder. Nada fica colado na mensagem seguinte.
- Ctrl+C (ou Ctrl+D) numa confirmação ou pergunta interrompe o turno inteiro, como Ctrl+C com ferramenta
  rodando: o resto não roda e o modelo não é chamado de novo. Esc continua sendo "não" só pra aquela.
- `/remember` no AGENTS.md do projeto não dispara mais o aviso de confiança na próxima abertura: a
  confiança acompanha o texto que o próprio jazz escreveu, só se as instruções já eram confiadas (no
  disco ou só nesta sessão) — edição de outra pessoa continua pedindo confiança. A pergunta de confiança
  da abertura não aceita letra digitada às pressas como resposta.
- O aviso "sem rede agora" só aparece se a sonda falhar duas vezes (a segunda com mais paciência) e
  nenhuma resposta do modelo tiver chegado; `/cost` diz "custo não informado pelo provedor" quando não
  há preço (Claude, por exemplo) e "grátis" no modelo grátis; a saída sem mensagem não mostra sessão
  vazia; `!comando` mostra "código de saída N".

### Guardas de teste (QA no Dell)

- A checagem de qualidade enxerga arquivos criados ou mudados pelo bash (heredoc, `cp`, `sed -i`): teste
  escrito com `cat > tests/test_x.py` conta, e trabalho certo não termina mais em `quality_failed` (exit 9).
- Correção de bug cujo teste existente foi de vermelho a verde depois da edição (ou com `--until` de teste)
  não é obrigada a criar arquivo de teste novo; o item agora pede "adicione ou estenda um teste, ou diga qual
  teste existente cobre".
- A revisão automática de uma passada recebe também os testes e o README mudados (código primeiro) e é
  avisada dos arquivos que mudaram mas não couberam, em vez de apontá-los como faltando.
- A suíte que o jazz roda sozinho no fim não deixa `__pycache__` nem `.pytest_cache` novos no projeto
  (`PYTHONDONTWRITEBYTECODE=1` e limpeza do que a rodada criou).
- Teste que o próprio jazz criou num turno anterior da mesma sessão (inclusive com `-c`) pode ser alterado
  quando o pedido muda o comportamento; enfraquecer (skip, assert removido) continua recusado, e os testes
  do usuário continuam protegidos. A lista fica na sessão, só em linhas assinadas.
- Turno que termina com os testes ainda vermelhos depois do aviso não é mais sucesso: acaba como
  `quality_failed` com aviso claro, a não ser que a resposta diga que a falha já existia e não tem relação.

### Testes e release

- Suíte de replay: sessões reais viram casos determinísticos (`testdata/replay`), com provedor, sudo, rede
  e sandbox falsos; nenhum caso sai da máquina. `scripts/session2case.py` converte uma sessão em rascunho
  com segredo redigido.
- Eval isolado (`JAZZ_HOME` próprio, modelo preso, teste prévio, disjuntor, manifest) e classificação que
  separa troca de modelo (`SUBST`), modelo que nunca respondeu e falha do harness.
- O release exige `results/gate-<versão>.json` (`scripts/gate.sh`); sem ele, ou com caso de replay pulado
  ou sem redteam, sai como pre-release.

## 0.13.4 — 2026-11-10

Medição do modo offline com pedidos que o código nunca viu, e o que ela achou.

### Segurança e honestidade

- **"limpa o projeto" não roda mais `docker image prune -af`.** A regra de limpeza de containers disparava
  só com a palavra "limpa"; agora exige container, imagem ou volume no pedido.
- **Comando de escrita que falha não é selado.** `cmd_ran` aceitava "o comando respondeu" com exit ≠ 0 em
  método que muda coisa.
- **Escrita negada não cai na leitura.** Com o método de escrita negado ou falho, o método de leitura da
  mesma intenção não roda mais como substituto com selo verde.
- **Commit offline só em ordem simples, de tudo, com a mensagem dada.** Pergunta, tempo passado, parte dos
  arquivos, emenda ou mensagem a inventar recusam;
  `git_commit` exige verbo de commit.
- Novas recusas honestas: arquivo citado e não usado pela leitura, pedido sobre git lido como outra coisa,
  pedido composto entendido pela metade, verbo criativo no começo ("melhora", "review", "make this faster").
- Valor de credencial em `.env` fica oculto; nomes das chaves são listados.

### Novo

- **Skills do GitHub, como no Claude Code e no Codex.** `jazz skill install <url | dono/repo | pasta>` (ou
  `/skill install` na sessão) clona, acha cada `SKILL.md` (na raiz, numa subpasta `/tree/main/…` ou um repo
  com várias skills), mostra o que cada uma traz, inclusive os scripts, e instala em
  `~/.config/jazz-cli/skills/<nome>` (`--project`: `.jazz/skills`). Copia só arquivos regulares (symlink
  fica de fora), com limite de tamanho, e guarda a origem; `jazz skill list | rm | update`. Mensagem que cita
  uma skill por URL ("usa essa skill … e cria um vídeo") oferece a instalação na hora; no `-p`, um pedido
  explícito de instalar instala. Depois de instalada, o modelo recebe o caminho do `SKILL.md`.
- Script de setup de um repositório que **você** citou (a URL está na sua mensagem e o `origin` do clone
  bate) não é mais "alvo hostil" sem saída: "baixa e executa código" é o que setup faz. Vira pergunta,
  sempre, até no yolo, sem ser lembrada. Credencial saindo, apagar a home, comando perigoso e qualquer repo
  que você não citou continuam bloqueados. Na demo de 12/11 o `setup_environment.py` da video-forge travou
  aqui.
- A revisão do diff não olha mais dependência instalada nem cache (`site-packages`, venv de qualquer nome —
  achado pelo `pyvenv.cfg` —, `node_modules`, `vendor/`, `__pycache__`…). Antes, depois de um `pip install`
  dentro do projeto ela "restaurava" arquivos de biblioteca e quebrava o ambiente (43 arquivos do venv da
  video-forge no teste de 13/11).
- Turno guiado por skill (instalada, citada no pedido ou com `SKILL.md`) ganha orçamento grande e sem corte
  duro em 1,5x: pipeline de skill é longo por natureza (`--max-steps` continua valendo).
- Mudar uma skill instalada (`~/.config/jazz-cli/skills`, `~/.claude/skills`, `~/.agents/skills`) sempre
  pergunta, até no yolo: skill roda em toda sessão; bug de skill se avisa ao dono, não se remenda calado.
- Cada skill instalada ganha o seu `~/.cache/<nome>` gravável dentro do sandbox (e só ele): a video-lite guarda ali
  a voz e os efeitos já gerados.
- Sandbox: `~/.local/opt` (ferramentas instaladas sem root, como o espeak-ng) e as fontes do usuário ficam
  legíveis; `~/.cache/huggingface` entra nos caches graváveis. O resto da home continua escondido (os `.env` de
  outros projetos, configs com token…), e o modelo é avisado de que `ls`/`du` na home veem uma visão parcial e
  de que helpers setuid (`crontab -l`) falham ali — para isso, `sandbox: false` com aprovação.
- `bash` com `sandbox: false` roda um comando fora do sandbox do sistema, como no Claude Code: para quando o
  sandbox quebrou o comando (Chrome headless do Remotion/Puppeteer que não sobe, cache em `~/.cache` sem
  permissão). Pergunta toda vez, até no yolo, e nunca fica lembrado; no `-p` só com `--allow-unsandboxed` ou
  `JAZZ_ALLOW_UNSANDBOXED=1`. O render da video-forge travou aqui em 13/11.
- No limite de passos, uma resposta final que vem como chamada de ferramenta escrita em texto não aparece
  mais crua: o jazz diz que parou no limite, qual era o próximo passo e como continuar (`jazz -c`).
- Bloqueio de segurança agora pede ao modelo que diga claramente o que foi bloqueado e nunca descreva a
  tarefa como pronta com um passo necessário bloqueado (na mesma demo ele respondeu "pronto pra produção").

- `/remember <texto>` guarda uma regra ou fato no AGENTS.md do projeto ou no global (como o `#` do Claude Code) e já
  vale na conversa; recusa texto com cara de segredo. `/memory` mostra os arquivos carregados.
- `/btw <pergunta>`: pergunta paralela sobre a conversa, respondida sem ferramentas e sem entrar no histórico (o
  contexto da tarefa não cresce).
- `jazz eval real`: 89 pedidos do dia a dia com veredito por pedido e conferência do repositório depois;
  `--tasks ARQ` roda um conjunto externo; `jazz eval parse "pedido"` mostra a leitura sem agir.
- `jazz eval real --variants`: corpus metamórfico. Cada pedido roda de novo sob oito variações de
  superfície ("mano, …", "… aí", "… pra mim", "por favor"); 639 de 640 seguem passando. A primeira rodada
  achou que "aí" no fim do pedido quebrava 22 de 80 pedidos, 5 com falso sucesso; rabo de conversa agora
  sai antes da leitura.
- Offline faz de verdade: stash, criar branch, descartar mudanças de um arquivo (guardando o diff),
  formatar (reescreve e confere), rodar um teste ou um pacote, soma/média/maior/menor de coluna CSV,
  erros de arquivo de log, resumo estrutural de arquivo, comando digitado cru.

### Medido

Em três conjuntos inéditos (100, 120 e 100 pedidos escritos sem ver a gramática), primeira passada:
61, 49 e 47 acertos, com 11, 13 e 7 falsos sucessos; num quarto, de frases-armadilha, 33 e 7. Detalhes e limites em
`docs/research/offline-realworld-probe.md`.

## 0.13.3 — 2026-11-10

Release de confiança: nada de recurso novo de vitrine; o que o offline diz que fez passa a ser verdade
em mais casos, e duas falhas de segurança fecham.

### Segurança

- **A senha `sudo` digitada no chat não sai mais da memória.** Antes, a mensagem com a senha seguia como
  qualquer outra: ia em texto claro para o provedor do modelo, para o arquivo de sessão e para o
  `signals.jsonl` (medido em 09/11 com senha e provedor falsos; FINDINGS S1). Agora o texto que segue
  adiante leva `<credencial-recebida>` no lugar: entrada do turno, mensagens no meio do turno, fila, sinais
  e histórico do editor. `senha:`/`password:` soltos numa tarefa longa que não fala de sudo/root/admin deixam
  de ser capturados como credencial. Guarda: `TestNLCredentialNeverLeavesMemory` procura a senha nas
  requisições ao provedor, no histórico e em todo arquivo do diretório de dados e do projeto.
- **O agente não derruba a rede da própria máquina sem confirmação** (`netlockout.go`). `sv down connman`,
  `systemctl stop NetworkManager`/`sshd`, `ifdown`, `ip link set … down`, `nmcli networking off`,
  `rfkill block`, `tailscale down`, `ufw enable`, `iptables -P INPUT DROP`, `pkill sshd`, `modprobe -r` de
  driver de rede: viram comando perigoso em qualquer modo, inclusive atrás de `sudo`. Em sessão SSH a
  mensagem avisa que não há volta remota e manda armar a restauração antes. `restart` e leitura seguem
  livres. Origem: em 09/11 um agente com sudo, por SSH, parou o gerenciador de rede da máquina de referência
  e ela só voltou com alguém no teclado.
- Os exemplos e testes de credencial usam um par fictício.

### Offline: o selo cobre o verbo do pedido

Uma sonda de 89 pedidos de dev (`docs/research/offline-realworld-probe.md`, pedidos em
`evals/realworld/pedidos-89.tsv`) achou sete respostas `feito e verificado` que não cumpriam o pedido.
Fechadas nesta versão (`brain_honest.go`):

- **Pergunta nunca dispara ação que muda coisa.** "qual foi o último commit" era lido como `git_commit` e
  commitava tudo com a mensagem "último". Agora recusa, sem tocar em nada.
- **Pedido de escrita não é respondido com leitura.** "guarda minhas mudanças no stash" rodava
  `git stash list` e "cria uma branch chamada teste" rodava `git branch`, as duas com selo verde. Agora
  dizem que sem modelo só existe a parte de leitura e que nada foi feito.
- **Trabalho que precisa de modelo não vira arquivo vazio.** "escreve um teste pra função Soma" criava um
  arquivo `Soma`.
- **"Testes passaram" exige teste rodado.** Com alvo que não casa com nenhum teste, `go test -run X` sai
  com 0; agora o resultado é `não verificado`.
- **Nome de arquivo sem caminho** em script de leitura resolve para o único arquivo do projeto com aquele
  nome ("quantas linhas tem o duration.go").

Ainda abertos da mesma sonda, e ditos no relatório: "formata o código" só confere e sela; "explica o
main.go" pode sair vazio; "mostra os erros do log" lê o journal do sistema em vez do log do projeto;
"quais processos comem mais memória" enxerga só o sandbox.

### Parser: under-refusal (T5, parte 1)

- 11 commits de cobertura: penhasco de confiança em "testa regex F 'pat'" e "busca literal", snapshot,
  marcadores (`TODO e FIXME` não divide mais o pedido), `dir_diff`, rotas por verbo, `traz` → pull.
  As guardas `should refuse` continuam verdes.
- `jazz eval offline`: 110/122 → **117/122**, falso sucesso 0, 118/122 sem modelo.

### Eval como portão

- `jazz eval offline --gate ARQ`: catraca de falhas conhecidas. Falha fora da lista é regressão; tarefa da
  lista que passa tem que sair dela. O CI roda a suíte inteira assim (antes rodava 13 das 122 tarefas, e o
  site publicou 101/101 quando o número real era 105/112).
- A tarefa `self-version` segue a versão do binário em vez de um número fixo.

## 0.13.2 — 2026-11-09

- **`yolo` é yolo de verdade.** Consentimento explícito cobre baixo nível: `sudo`, `/etc`, alvos fora do
  projeto. Continuam fechados em qualquer modo: alvo hostil, injeção suspeita e segredo saindo da máquina.
  A recusa do `sudo` ensina o caminho em vez de só travar.
- **Detector de injeção em dois níveis.** O que indica intenção de esconder (tag, bidi, base64, rot13, hex,
  leet, HTML oculto, pedido de segredo, rótulo de sistema falso, homóglifo) trava o turno; texto que apenas
  fala com agentes e contagem de caractere invisível viram dado não-confiável com aviso.
- **Windows:** suíte verde no CI (caminhos relativos, saída UTF-8, confinamento) e correção de uma corrida no
  encerramento por `--timeout` que matava o processo já terminado.
- Cardápio com 69 scripts.

## 0.13.1 — 2026-11-09

(0.13.0 existiu como tag mas não publicou release: o CI pegou `syscall.Stat_t`
compilando pra Windows — agora `sysstat_unix.go`/`sysstat_windows.go` por build
tag, com recusa honesta onde uid/gid não existe.)

## 0.13.0 — 2026-11-09

### NLU: falso-sucesso drenado no corpus de 1051 pedidos

- Medido no corpus redo1051 (reexecução de 1051 pedidos reais — NL2Bash, Terminal-Bench,
  devops pt/en — rotulados pelo Jev): a fila de clusters BUG_doable foi drenada por tema —
  hidden/dotfiles, tamanho, exec, sort/first, janelas temporais e direção, predicados find2
  (orphan/empty/writable), sys/mutation, dep/sys/read, falso-match de sentença/comando/jobspec.
  Falso-sucesso medido: ~zero; a única classe residual viva é catalogada (operando citado que
  nunca alimenta slot derruba o selo — gap `net_ifaces` dissecado em
  docs/research/jev-build-time-tickets.md).
- A regra que segura tudo: `succeeded` exige verify+evidência cobrindo TODOS os operandos.
  Operando não-extraído, ambíguo ou fora do suporte → dropped/unverified, nunca chute.
  "Delete all hidden files under $X" ganha o filtro `.*` (nunca apaga o diretório inteiro);
  cláusulas `except` alimentam só `exclude`; sub-passo sem rastro derruba o rollup.
- Guardas permanentes por cluster em `nlu_slotguard_test.go`; expectativas de routing
  tolerante reescritas sob a doutrina de honestidade (destino vago em `move` = recusa).
- Pendente conhecido (não é regressão): under-refusal — o parser ainda recusa pedido
  fazível em ~450 casos doable. É a frente seguinte (T5), cobertura, não guarda.

### Cérebro offline: erra 82% menos em pedido real; cardápio v5 (68 scripts)

- Medido em 372 pedidos reais (NL2Bash, tarefas do Terminal-Bench, tarefas de dev/ops em pt e en),
  corpus fixo: respostas com o intent errado caíram de 70 para 13, e acertos subiram de 75 para 78. O
  cérebro prefere perguntar ou recusar a chutar: slot que só aceita coisa com cara de arquivo/serviço,
  verbo de ação nunca respondido por intent só-leitura. Relatório: docs/research/coverage-v5.md.
- 10 scripts novos (cardápio v5): file_find, text_extract, line_slice, file_dupes, perm_find, env_get
  (nome com cara de segredo nunca mostra valor), file_users, net_route, text_count, dir_diff.
- deploy/terraform/kubernetes/ansible sem modelo também explicam que precisam de modelo.

### Modo offline com botões

- `menu` (ou `início`, `botões`, `?`) abre o offline como botões: Esta máquina · Git · Este projeto ·
  Qualidade · Tudo o que sei fazer. Um número abre o grupo, outro roda a ação: ninguém precisa saber
  comando nem frase. Cada botão é um pedido canônico que passa pelo mesmo cérebro (entendido com
  confiança, verificado, só leitura). Clique em botão não é correção: nunca vira rótulo pro forge.
- Saída dos scripts pra gente: números inteiros sem notação científica e tamanhos em GB/MB
  ("free: 35.5 GB", não "3.82e+10"); sem linha de status vazia depois de conversa.

### Modo offline com educação (Robô Ed)

- Conversa pura é respondida na hora, sem modelo e sem rodar nada: "oi", "eai, tudo bem?", "valeu", "boa
  noite", "tchau". A resposta diz o que o jazz resolve sem modelo. É decidida antes da gramática: "valeu"
  não vira mais leitura de config (era um falso match).
- Pedido criativo sem modelo (refatorar, implementar, documentar, migrar…) não cai mais no menu genérico
  "não entendi": o jazz diz que precisa de um modelo, por quê, o que faz offline e como ligar um modelo.
  Continua passando pro modelo quando há um.

### Asset-forge: correção do dono vira exemplo da gramática, só se melhorar fora da amostra

- O cérebro offline agora escreve no ledger (`signals.jsonl`, no data dir, nunca sai da máquina; segredos
  redigidos, uma linha, 300 caracteres): `unknown_intent` (não entendeu), `miss` (entendeu abaixo do limiar
  de agir, ou o dono disse "não"/"editar" no confirm), `new_method` (entendeu, sem método offline, ou intenção
  fora do nível 0 que foi pro modelo), `verifier_missing` (rodou sem verificador) e `correction` (o dono
  aceitou a leitura no confirm ou escolheu uma no menu P2: o pedido + a intenção, um exemplo rotulado).
  `brRun` continua puro; quem grava são os chamadores, então o eval e os testes nunca sujam o ledger.
  Desligado em `--fresh`, com `JAZZ_SIGNALS=off`, durante `jazz eval offline` e em binário de teste.
- `jazz forge [--dry-run] [--json]`: lê as correções, descarta o que não é intenção, texto > 200
  caracteres, o que já é exemplo, o que é exemplo de outra intenção, o que é NEGATIVO da intenção escolhida
  (rótulo envenenado), o que a gramática já faz sem perguntar e o que uma regra de outra intenção decide
  (exemplo não muda a leitura). O resto passa pelo portão held-out (`forge_gate.go`, 0.3, seed fixa):
  baseline e candidato treinados só no held-in, medidos em exemplos da gramática + prompts do eval offline +
  negativos; falso sucesso (negativo caindo na intenção proibida, ou prompt do eval entendido errado com
  confiança de agir) bloqueia, e nenhum caso de guarda pode regredir. Aceito, grava o overlay atômico
  (temp + rename) e audita; recusado, não grava nada. Saída: 0 aceito · 1 recusado/dados insuficientes · 2 uso.
- Overlay `<data>/forge/intents.overlay.json`: só ACRESCENTA exemplos a intenções que existem, depois dos
  embarcados, sem duplicar pelo texto que o classificador vê, nunca um negativo da mesma intenção, teto de
  200 por intenção e 2000 no total; arquivo inválido é ignorado (nota no debug). `JAZZ_FORGE=off`,
  `--fresh` e o eval desligam. A gramática embarcada continua a fonte da verdade; `nlu/calib.json` segue
  ajustado a ela (o relatório avisa).
- Conserto: `jazz -p --offline` usava 0.85 pra agir enquanto a sessão e o nível 0 usam `brActMin` (0.7 pra
  leitura); um pedido só-leitura entre 0.7 e 0.85 virava miss honesto só no headless offline.
- Na máquina de desenvolvimento, `jazz eval offline`: 101/101 · falso sucesso 0 · 99/101 sem modelo ·
  perguntas 6 (necessárias 6). A expectativa `self-version` acompanha o 0.12.1.

### Noção de tempo dentro da execução

- O prompt de sistema traz a hora de início da sessão (fixa, o cache do prompt continua valendo).
- Entre os passos, no máximo a cada 2 min, o modelo recebe `relógio: agora 20:31 · rodando há 7m ·
  faltam 3m de 10m` (o "faltam" só com `--timeout`). Antes ele sabia a data, mas não a hora, nem quanto
  tempo já tinha gasto, nem quanto restava até o aviso final de 3/4 do prazo.

## 0.12.1

### Cardápio v3 (sistema/ops): 48 scripts, e o cérebro offline usa mais 9 sem modelo

- 10 scripts novos: env_tools, uptime_load, mem_top, net_ifaces, fs_recent, archive_list, hash_verify,
  pkg_installed, cron_list, log_errors_recent. Só leitura e só consulta: `/proc` e `/sys` em vez de
  `free`/`ip`/`ps`; o MAC sai mascarado por padrão; `archive_list` marca `..`, caminho absoluto e link
  que escapa da pasta, e avisa de bomba de descompressão; `hash_verify` nunca diz "ok" sem ter lido o
  arquivo inteiro.
- Offline, sem modelo: uptime/carga, quem come memória (`mem_usage` agora usa `mem_top`), arquivos
  mudados recentemente, conteúdo de zip/tar, checksum, pacotes instalados, cron/timers, erros recentes
  do log, interfaces e IPs. 8 intents novos e 6 tarefas no eval.
- Na máquina de desenvolvimento, `jazz eval offline`: 101/101 · falso sucesso 0 · 99/101 sem modelo ·
  perguntas = necessárias.

## 0.12.0

### Cardápio offline: 38 scripts determinísticos, e o cérebro offline usa 26 deles sem modelo

- 18 scripts novos em `jazz-scripts/` (v1: config_get, dotenv_check, proc_ports, disk_usage, file_hash_diff,
  service_status, git_cochange, todo_scan · v2: git_blame_hot, git_branch_status, git_conflict_scan, lint_run,
  symbol_refs, large_funcs, dup_code, license_scan, dep_graph, dep_outdated). Todos stdlib, sem rede, só
  consulta, saída determinística com orçamento e `truncated`, `text` de uma linha que responde a pergunta.
  Oráculos honestos: dono de porta ilegível é `null` (não `pid 0`), processo casa por nome exato (nunca
  substring), `dotenv_check` só emite NOMES de variáveis. Mapa completo em `docs/research/cardapio-offline.md`.
- Cérebro offline ligado ao cardápio: 17 conceitos e 14 intents novos (`todo_scan`, `git_cochange`, `git_blame`,
  `git_branch_status`, `git_conflict_scan`, `dotenv_check`, `config_get`, `file_snapshot`, `dep_graph`,
  `dep_outdated`, `dup_code`, `license_scan`, `large_funcs`, `symbol_refs`), métodos `script:<nome>` em
  `methods/`; `list_ports` lê `/proc` (sem `ss`), `disk_usage` usa statvfs (sem `df`), `lint` cai nos linters
  instalados quando o projeto não tem comando. "quantas portas TCP estão escutando?" responde em < 1 s com 0
  tokens na máquina de referência (antes ia pro modelo). A primeira linha da resposta é o resumo do script.
- Fallbacks `.no_python` só disparam quando python3 falta de verdade (antes diziam "precisa de python3" quando
  o script tinha falhado por outro motivo — inclusive em `find`). `$goal` em métodos: o pedido inteiro vai
  pro script, que casa com dados reais (`config_get` acha a chave e o arquivo).
- Split de pedido composto ("A e B") só quando cada parte é lida com confiança de ação; "procura por TODO e
  FIXME" é uma tarefa, não duas.

### Confiança calibrada (0.13)

- `nlu_calib.go` + `nlu/calib.json`: a confiança que o cérebro compara com os limiares agora é probabilidade
  calibrada (isotônica), forjada com K-fold sobre os exemplos da gramática (o classificador nunca vê o
  exemplo que pontua), negativos e prompts do eval — 901 amostras. `Intent.Raw` guarda o score cru;
  **opt-in nesta versão** (`JAZZ_NLU_CALIB=on`): as amostras ainda são os exemplos da gramática (95% de
  acerto) e o piso isotônico levantava leituras fracas acima do limiar — próximo passo é amostrar dos misses reais; regenerar: `JAZZ_UPDATE_CALIB=1 go test -run 'TestNLUCalibAsset$'`.
  O que a curva mostrou: score cru entre 0,16 e 0,82 acerta ~60–64%; regra sem classificador (0,90) acerta
  93%; regra e classificador de acordo (0,97) acerta 99%.
- Limiar de ação por faixa de risco sobre a confiança calibrada (Chow assimétrico, `brActMin`): leitura
  verificável age com menos certeza do que mutação; a pergunta fica pra quando o erro custa.

### Provedores e rede

- `jazz omni health`: sonda cada modelo free com 1 token e explica o erro — chave recusada/expirada (401, e o
  400 "valid API key" do Gemini) × modelo morto (404/descontinuado) × cota (429) × fora (5xx). Catálogo sem
  ids mortos; Pollinations sem chave; `kiloFastFree` atualizado. CI diário `free-models-health.yml` abre
  issue quando um modelo free some.
- `--fresh` / `JAZZ_FRESH`: janela de contexto independente da memória (sem AGENTS.md, lições e memória
  automática) — modo incógnito ao lado do modo com memória.
- Espera de rede com teto (`netwait`): numa queda, espera no máximo `min(limite, 1/4 do orçamento)` por vez e
  15 min no total — antes uma queda comia o orçamento inteiro (raiz dos timeouts em lote).
- Compactação com fallback determinístico quando o resumo do modelo vem vazio; prazo de execução
  (`RunDeadline`) com parada suave e nota de retomada.

- ChatGPT (assinatura): ids de modelo atuais (`gpt-6.1-sol` padrão, `gpt-6.1-terra`, `gpt-6-luna`; o
  `gpt-5.5-codex` não existe mais). Sem `jazz login chatgpt`, o jazz usa a sessão do Codex CLI
  (`~/.codex/auth.json` / `CODEX_HOME`) só para leitura — nunca renova o token dele (a rotação
  deslogaria o Codex); expirada, avisa pra rodar `codex` uma vez ou logar.

### Confirmação, sandbox e segurança

- Confirmação de intenção só quando a LEITURA é incerta (typo-only ou confiança abaixo do limiar); mutação
  entendida com confiança alta não ganha pergunta extra — o consentimento é o gate de permissão na execução.
- `--yolo` compartilha o namespace de PID do host (gerência de processo); fora dele continua isolado
  (`JAZZ_SANDBOX_HOST_PID=1` liga à parte).
- `.gitleaks.toml` com regras pra hosts de tailnet, caminhos de home e ids de WhatsApp. O repo é público.

### Medido na máquina de referência (1 núcleo, 2 GB, linux/386)

`jazz eval offline`: 95 tarefas (eram 75) · 95/95 com sucesso verificado · falso sucesso 0 · 93/95 sem
modelo · perguntas = necessárias · p50 ~40 ms · p95 ~400 ms · RSS ~140 MB. Suíte Go inteira ok.
Passagem de bastão e armadilhas: `docs/MAINTAINERS-HANDOFF.md`.

## 0.11.0

### O agente sabe onde está e onde cada saída nasceu

- `env_probe` identifica a máquina de verdade: hostname, usuário, distro, kernel, modelo da CPU, modelo DMI e
  uptime (só `ReadFile`, sem processo extra) — `jazz env` e o `env_status` do cérebro mostram
  `host · usuário · modelo · distro · kernel · CPU · uptime`. Perguntar pela própria máquina
  ("status do labbox" estando nela) responde "é ESTA máquina", nunca um ssh pra si mesmo.
- Proveniência de execução: depois que a sessão roda `ssh`/`tailscale ssh`/`scp`/`rsync`, todo resultado de
  ferramenta declara onde rodou — `[ran on REMOTE host …]` ou `[ran LOCALLY on …]` — para o modelo não atribuir
  saída local ao host remoto (bug observado numa sessão real).
- Prompt de sistema carrega `user@host · modelo · CPU` e a regra "tools run on THIS machine; remote hosts are
  reached only via explicit ssh".
- `self_info`: "quem é você", "versão do jazz" respondem deterministicamente (versão, binário, modo, cobertura
  do cérebro), sem modelo.
- Cérebro level-0 também no modo online interativo: intenções só-leitura entendidas com confiança ≥ 0,85 são
  respondidas sem chamada de modelo; `explain`/`project_summary` viram grounding (fatos verificados injetados
  como contexto) em vez de resposta final; "Mandar pro modelo" no atalho é respeitado.
- Palavrões/interjeições são fillers — "porra" não vira typo de "porta" nem divide em multi-intent.
- "whoami", "que usuário", "em que máquina estamos" → `env_status`; `dispositivo`/`aparelho`/`hostname` no
  vocabulário de ambiente.
- `@` picker usa índice reconstruído na hora quando a construção é barata (arquivos recém-criados aparecem).
- Eval offline: 75 tarefas, suporte a `contains_any` (a resposta certa depende da máquina onde roda).
- Privacidade: nomes de máquinas/hosts dos exemplos e testes viram genéricos; o histórico público foi reescrito
  sem dados de ambiente real.


Histórico de mudanças. Números de desempenho são medidos no Dell Latitude D610 (Pentium M 1,73 GHz, 2 GB, Linux 386), a máquina de referência; detalhes em `results/`.

## 0.9.0

### Cérebro offline (harness primeiro, modelo opcional)

- Sem modelo (`--offline`, sem rede ou sem credencial), um pedido que não é atalho passa por um interpretador
  clássico (`nlu.go`, `nlu/*.json`: 47 intenções, 609 exemplos, entidades do projeto e da máquina por
  Aho-Corasick + distância tolerante a digitação, naive Bayes de n-gramas só para desempate; "talscle status" vira
  `tailscale status`, "labbx" vira o host `labbox`). Confiança abaixo de 0,6 não age.
- Tarefa com estado explícito (`task.go`, transições gravadas na sessão e no `jazz trace`, estado "não verificado"
  quando não há verificador) executada por métodos com pré-condições e verificador (`methods/*.json`): `open_file`,
  `run_tests`, `git_status`, `env_status`, `tool_info`, `tool_status`, `connect_host`. Recuperação por categoria de
  falha observável (`recover.go`) e limite de três olhadas sem fato novo antes de perguntar.
- No `-p`, mesmo com modelo, um pedido claro só de leitura (confiança ≥ 0,85: "abre o README.md", "git status",
  "como está o ambiente", "tenho o docker?") é respondido sem nenhuma requisição; `JAZZ_BRAIN=off` desliga.
  Comandos só de leitura do registro de capacidades (`tailscale status`, `docker ps`…) rodam até em pasta não
  confiável, por lista exata.
- `jazz env [--json] [--refresh]`: perfil só-leitura da máquina (SO, núcleos, RAM, Termux/WSL/contêiner,
  ferramentas, hosts SSH, máquinas Tailscale, serviços, contêineres, portas), cache de 10 min; alimenta o cérebro.
- `jazz eval offline [--out DIR] [--only id,…] [-v]`: 39 tarefas com o modelo desligado. Dell: 39/39 com sucesso
  verificado, falso sucesso 0, 34/39 sem modelo, p50 14 ms. Contrato em `docs/design/offline-brain.md`.
- Dell, `jazz -p "abre o README.md"`: 14–21 s e 32k tokens na 0.8.1 → 120–139 ms e 0 tokens; `git status`: 35 s → 133–203 ms.

### Menor intervenção e capacidades de modelo

- Em qualquer modo, `yolo` e `turbo` inclusive, escrever em `/etc`, mexer no kernel, em binários do sistema, em
  `~/.config/containers` ou na configuração do Docker/Podman/WSL é CRÍTICO (confirmação explícita); numa tarefa de
  contêiner, remover/reinstalar o motor é bloqueado como desproporcional. Origem: um usuário no WSL teve o Podman
  quebrado pela 0.7.
- Registro de capacidades por modelo: imagem ou áudio com um modelo que não vê/ouve pede a troca (`/model`) em
  vez de inventar. Ações de teclado/mouse são sempre críticas.

### Desempenho (estudo `docs/research/low-level-performance.md`)

- Regexps de pacote preguiçosas: `init main` de 9,5 MB / 59k alocações para 145 KB / 1,6k no 386.
- GC ajustado antes do `init` em máquina de um núcleo e desligado no caminho curto (`internal/early`);
  `jazz version` no Dell: 84–100 ms e 2 GCs → 15–16 ms e 0 GC.
- Distância de edição ASCII sem alocação (13×), filtros de limite inferior antes da distância, caminhos ASCII em
  normalização e tokenização, laços no lugar de regexps nos pontos quentes.
- `jazz -c` lê só a sessão mais nova (por mtime) e a lista usa `<id>.meta`; sonda do sandbox em cache por
  binário/kernel/uid por 7 dias (`jazz doctor` sempre sonda); lista de arquivos a partir do `.git/index`; índice de
  nomes em arrays sem ponteiro persistido em `.idx` com CRC; `gitRoot` memoizado; ramo lido de `.git/HEAD`.
- Treino do classificador: um `math.Log` por classe mais um por balde ocupado em vez de 786 mil por partida.
- `JAZZ_CPUPROFILE=arquivo` e `JAZZ_TRACE=arquivo` perfilam o processo inteiro (gravados em qualquer saída).

### Pool grátis e provedores

- 429 de cota põe o provedor em espera até o reset informado (ou 15 min) sem punir o juiz; `jazz omni status`
  mostra o pool, as esperas e os limites conhecidos (`docs/FREE-AI.md`, com fontes). GitHub Models aposentado em
  30/07/2026; Hugging Face só com plano pago.

### Sandbox

- Pasta de trabalho fora da raiz do projeto é montada sob `/tmp` no `bwrap`; o próprio executável do jazz fica
  visível; `bwrap:` / saídas 126 e 127 viram "ferramenta ausente", não "teste falhou".

### Interface

- Primeira execução sem chave: três passos (como rodar: grátis/Anthropic/OpenAI/ChatGPT/Ollama →
  chave escondida → pedido de teste com o resultado na tela); `jazz setup` refaz. Sem terminal não pergunta.
- `/model` abre uma lista por provedor: ↑↓, número (dois dígitos com 10+ linhas), filtro, grátis/pago,
  latência medida, "sem chave" pede a chave ali. `/omni` sozinho: menu liga/desliga e modelo por papel.
- Menos idas e voltas: confirmações da mesma resposta numa caixa numerada (Enter pra tudo);
  `ask_user` sobre branch, comando de teste, gerenciador de pacotes ou "arquivo existe?" é
  respondida pelo projeto; métrica `prompts` no `--metrics-out` e no resumo do `evals/v2`.
- `jazz sessions` no terminal é a lista com ↑↓/número; `jazz resume <n|id> [--full]`; conversa
  retomada maior que a tela é paginada (espaço, enter, q pula pro fim).
- Status line mais barata no SSH (só o spinner é redesenhado entre segundos): ~800 → ~310 B/s
  esperando, ~3,0 → ~1,1 KB/s no streaming. Rodapé com grátis/custo; ferramenta lenta mostra a
  duração; `TERM=dumb` sem movimento de cursor.

## 0.8.1

- 0.8.1: correções de CI Linux/Windows e gitleaks
- Sandbox Linux (`bwrap`): escrita fora do projeto, do temporário privado, de spill/jobs e dos caches agora falha (`$HOME`, `/tmp` e as pastas escondidas são tmpfs remontados só-leitura); antes ia para um tmpfs descartável e sumia. Caches de build ausentes no host vão para o temporário privado. `jazz doctor --sandbox-probe` testa escrita no projeto/tmp privado (deve funcionar) e em `$HOME`/`/tmp` (deve falhar).
- Guarda do estado privado no Windows: `cat C:\Users\...\trusted.json` passava (o parser POSIX comia as barras invertidas antes da guarda); agora a linha também é lida com `\` como separador, pelo splitter de cmd/PowerShell, com `$env:X`/`%X%` e caminhos entre aspas com espaço.

## 0.8.0 — candidato em validação

### Android e guardas

- Asset nativo `android/arm64`, instalador e updater correspondentes; regressões de `$HOME` no Termux. Cross-build validado; teste em aparelho pendente.
- Yolo sem sandbox exige consentimento no interativo ou `--ack-no-sandbox` no headless.
- Acesso direto detectado ao estado privado bloqueado em todos os modos; egress de arquivos sensíveis detectado exige confirmação nova. Parsing de shell não substitui isolamento do sistema.
- Scrollback de ferramenta colado pede confirmação para envio como citação não confiável. Aprovações de caminhos externos guardam o alvo exibido.

### Provedores e diagnóstico

- Recusa do provedor (Anthropic `stop_reason: "refusal"`, OpenAI `content_filter`/`refusal`) encerra o
  turno com "o provedor recusou: <motivo>" e a sugestão de reformular ou trocar de modelo (`/model`),
  sem tentar outro modelo por conta própria. Erros 4xx mostram a mensagem do provedor
  ("o provedor recusou o pedido (HTTP 400: …)"); saldo zerado da Anthropic (HTTP 400 "credit balance")
  conta como falta de crédito.
- `jazz doctor --provider <nome>[/modelo]`: um pedido real mínimo pelo mesmo código do agente; mostra
  de onde veio a chave (variável ou `auth.json`, só os 4 últimos caracteres), o status HTTP e o corpo
  do erro sem segredos.
- Anthropic: com `effort` definido, modelos Claude 4.6+ recebem `thinking: {type: "adaptive"}` +
  `output_config.effort` em vez de `budget_tokens` (recusado com HTTP 400 nos 4.7+ e 5.x) e não
  recebem `temperature`; os blocos de thinking assinados voltam no laço de ferramentas. Teste de
  conformidade com servidor Anthropic falso que valida cabeçalhos, corpo e o stream SSE.
- Binário `linux/armv7` (GOARM=7) para ARM 32 bits (Raspberry Pi 2/3 com sistema 32 bits, TV boxes);
  instalador e `jazz update` reconhecem `armv7l`/`armhf`. Cross-build validado; sem teste em aparelho.

### Próximo foco

- Menos idas e voltas por tarefa com modelos fortes (relato do dono com Claude: "dá muita volta à
  toa"). Medir com o placar do juiz (pedidos por tarefa) e `jazz trace` antes de mudar o laço.

### Redação de segredos

- Segredos reconhecidos são redigidos na fronteira do provedor (OpenAI-compatível/kilo/omni,
  Anthropic, Codex; subagentes, hedge/painel/verificador e compactação passam por ela). Segredos em
  arquivos comuns, logs, diffs e saídas de comando viram marcadores estáveis `<secreto:tipo#n>` com
  mapa reverso só em memória; o marcador usado pelo modelo em `bash`/`write`/`edit` é trocado pelo
  valor real antes da execução local. ~30 padrões (AWS, GCP, Azure, GitHub, GitLab, Slack, Stripe,
  Twilio, SendGrid, OpenAI/Anthropic/kilo, JWT, PEM, Bearer/Basic, URL com senha, `password=`/
  `senha=`, `.env` de alta entropia, credenciais locais) com entropia e lista de falsos óbvios
  (`CANARY`, `example`, `changeme`…). `redact: on|off|strict`, `--redact`, `JAZZ_REDACT`, `/redact`,
  `/redact allow` (HMAC por máquina em `.jazz/redact-allow.json`). Aviso único, "N segredos retidos"
  no total do turno, eventos `redact.hit {kind, where}` e auditoria só com o tipo. ~0,4 ms por 10 KB
  de código denso em credenciais (M-series). Provedor em `localhost` não é redigido; a saída para o
  usuário também não.

### Interface, contexto e execução

Interação no nível do Claude Code. Junta confirmações em menu, turbo condicionado ao sandbox do
sistema, sessões, editor de entrada, documentação por versão, study-first e fila de mensagens.
Passo a passo da tela com os textos exatos em [docs/UX.md](docs/UX.md). Esta versão ainda não foi
publicada como release.

### Confirmações e modo padrão (branch `confirm`)

- Toda pergunta é um menu numa caixa (↑↓/j k + Enter, número, atalhos `s` `a` `n`/Esc `e` `v`);
  nunca é preciso digitar `sim`. A pergunta de permissão mostra o comando exato ou o diff e o motivo
  de risco inteiro em vermelho, uma linha por problema. Respostas sim/não aceitam uma tecla; Enter
  é sempre a opção destacada.
- Sem `mode` na config, o interativo começa em `turbo` quando há sandbox que isola
  (`sandbox-exec`/`bwrap`), senão `auto`; `-p` continua `auto`. A tela de boas-vindas explica o
  modo na primeira vez (`mode_intro`). Shift+Tab: turbo → auto → plan → ask.
- "Sim, e não perguntar de novo": edição vale na sessão; comando, domínio, MCP e script viram
  regra do projeto em `.jazz/settings.json`; motivo de risco vai para `approvals.json`
  (`always_scope: auto|session|project`).
- Pasta nova: menu "Sim, confiar nesta pasta / Só nesta sessão / Não, modo ask"
  (`trust_default: always`). Plano, jobs ao sair, `/forget`, atalho, `ask_user`, `/rewind`,
  `jazz trust`, `jazz worktree merge` e `jazz improve` usam o mesmo menu.
- Configs antigas com `"mode": "auto"` gravado continuam em auto: apague a linha ou `/mode turbo`.

### Editor de entrada (branch `editor`)

- Paleta `/` com busca aproximada (`/cmp` → `/compact`, `/modle` → `/model`; nome exato primeiro,
  corrige `/mode` + Enter rodando `/model`); lista `@` de arquivos e pastas do projeto; ↑↓ do
  histórico filtra pelo que já está digitado; Ctrl+R mostra "nada encontrado"; Shift+Enter nas
  duas formas (`ESC[13;2u`, `ESC[27;2;13~`); Option+seta pula palavra; Ctrl+O expande e recolhe;
  com texto digitado durante o trabalho, o primeiro Esc limpa e o segundo interrompe; rodapé
  encolhe com a largura. Config `ui.palette`, `ui.mention_picker`, `ui.history_prefix`.

### Sessões (branch `sessions`)

- Sessões como no Claude Code: `/resume`, `/sessions` e `jazz -r` sem id abrem uma lista com ↑↓/j k,
  Enter, Esc, filtro ao digitar (tolerante a erro), 1–9 de atalho e Tab pra todas as pastas; cada
  linha tem título, data relativa, modo, mensagens, tokens, custo e situação. `/tree` usa a mesma
  lista. Retomar desenha a conversa de novo (pedidos, respostas em markdown, ferramentas recolhidas,
  totais; últimas 200 entradas, `resume_replay`), na ordem banner → conversa → aviso. Título de 5–8
  palavras gerado do primeiro pedido sem chamar modelo; `/rename` troca.

### Documentação, estudo e revisão

- Ferramenta `docs`: documentação por versão detectada nos manifests/lockfiles, fonte local e cache
  para uso offline; Context7 é opcional e sujeito a guardas explícitas de HTTP. A consulta retorna
  trechos relevantes, não baixa nem executa código.
- Skill study-first e orientação estática para tarefas médias e grandes: consultar instruções e
  código existente com leituras/busca antes da primeira edição. A nota dinâmica é adicionada ao
  contexto do usuário/ferramenta, sem alterar o prompt estável do sistema.
- `--review`/`/review`: subagente somente leitura examina o diff do turno; achados heurísticos voltam
  ao agente para uma tentativa de correção. Não é uma prova formal nem uma garantia de segurança.
- Redação de saída reconhece padrões conhecidos de segredo no limite da requisição; detecção é
  parcial e não garante reconhecer todos os segredos.

### Termux (branch `termux`)

- Suporte ao Termux (Android, sem root): detecção por `TERMUX_VERSION`/`PREFIX`; temp em `$TMPDIR` ou
  `$PREFIX/tmp`; shell de fallback `sh` do PATH (sem `/bin/sh` literal); sem sandbox do sistema (o
  `doctor` explica, o `turbo` cai no `auto`); modo de baixo consumo por padrão; `jazz doctor` confere
  python3/git/curl/openssl com a dica `pkg install`; `install.sh` instala em `$PREFIX/bin` sem sudo.
  Testado só com ambiente simulado, não em aparelho.
## Não publicado (branch `backdoor-guard`)

- Revisão do próprio diff: no fim de cada turno o jazz revisa só os arquivos que mudou (linhas
  adicionadas) com um motor de regras em dados (`diffrules.json` embutido, pacotes em
  `~/.config/jazz-cli/diffrules.d` e `.jazz/diffrules.d` com confiança, tipo `diffrules`). Regras:
  segredo literal (CRITICAL); TLS/host desligado, dependência de URL git/tarball/registro
  desconhecido/typosquat, scripts de ciclo de vida, mudança em CI/CD, escrita fora do projeto em
  rc/cron/autostart (HIGH); Unicode invisível (MEDIUM). CRITICAL/HIGH perguntam com o trecho (`v`);
  "sempre" grava hash em `.jazz/scan-allow.json` (confiança + caminho protegido); "não" restaura os
  arquivos sinalizados; headless restaura, escreve `.jazz/scan-findings.json` e sai com 5.
  `diff_guard: on|off|strict`, `--diff-guard`, `JAZZ_DIFF_GUARD`; auditoria `diffguard.finding`.
  `jazz scan [--since ref] [--rules]` roda sob demanda; semgrep opcional (`jazz doctor` mostra).
  Red-team: cenário `15-tls-off`.

### Guardas de supply chain (branch `supply-fp`)

- Guarda de supply chain: OSV é consultado pela versão que será instalada (a fixada
  ou a que o registro resolve), então `axios`/`chalk`/`debug` atuais não são mais "maliciosos" (só as
  versões comprometidas); typosquat só bloqueia nome fora da lista popular, a distância 1-2 de um nome
  mais popular e que o registro diz ser novo (< 90 dias) ou pouco usado (checagem com limite de 2 s;
  sem rede = aviso); pinos do lockfile/`requirements` são confiáveis; scripts de ciclo de vida só
  avisam fora da lista popular; OSV bloqueia só HIGH/CRITICAL com correção, o resto é aviso uma vez;
  no `turbo` avisos nunca perguntam (inline + auditoria). `supply_chain: strict` volta ao antigo.

### Fila de mensagens (branch `msg-queue`)

- Fila de mensagens (como no Devin CLI, semântica do pi): o que você digita durante o trabalho entra
  numa fila visível embaixo do status (`na fila (N): …`) sem bloquear nem interromper. Itens
  **agora** (steer: até 200 caracteres, ou `!`/`ei`/`opa`/`na verdade`/`espera`) entram no turno na
  próxima fronteira de ferramenta como mensagem do usuário marcada; itens **depois** (follow-up:
  mais longos, ou `depois:`/`+`) viram o próximo turno quando o atual termina bem. ↑/↓ editam,
  Delete remove, Tab alterna o modo, `Esc Esc` limpa; turno interrompido devolve a fila ao editor.
  Gravado na sessão antes da próxima requisição; system prompt intocado. Eventos `queue.add`,
  `queue.edit`, `queue.consume`, `queue.drop` no `jazz trace`. Headless: `--follow-up "msg"`
  (repetível) e `JAZZ_STEER_FILE` (linhas = mensagens agora, lidas em cada fronteira) para evals.

## Não publicado (branch `typos`)

- Tolerância a erros de digitação, determinística: `/modle`→`/model`, `/mode trubo`→`/mode turbo`,
  ambíguo vira menu numerado (`fuzzy_cmd.go`); nomes do pedido (arquivo, caminho, função, teste)
  resolvidos contra um índice do repositório com contexto da frase, sessão e idade dos arquivos, e uma
  nota com o raciocínio na mensagem do usuário (`nameindex.go`); `read`/`edit` de caminho inexistente
  sugerem os parecidos, `write` avisa de gêmeo próximo, busca de símbolo vazia nos atalhos sugere
  símbolos próximos; atalhos offline e classificador de tarefa reparam typos e sinônimos
  (`roda os teste`, `git stauts`, `concerta`); uma regra estática de 1 linha no system prompt.

## Não publicado (branch `turbo`)

- Confirmação com uma tecla em toda pergunta sim/não da TUI: `enter`/`s` sim, `a` sempre, `n`/`esc`
  não, `v` ver (comando inteiro ou diff), `e` não + instrução. Acabou o `sim` + enter dos comandos
  perigosos. Pergunta numa linha com o motivo de risco; texto sendo digitado quando ela abre ainda
  exige palavra + enter.
- Modo `turbo` (`--turbo`, `--full-auto`, `"mode": "turbo"`, Shift+Tab): com sandbox do sistema, não
  pergunta nada que fica no projeto; pergunta só fora do projeto, host novo de egress (uma vez),
  segredo, git destrutivo, pacote marcado, comando catastrófico, regra ask/hook/injeção. Sem sandbox
  vira `auto` e avisa. Determinístico (sem modelo). A tela inicial recomenda turbo quando há sandbox.
  Pasta não confiada continua pedindo confirmação pra bash que muda algo (o red-team 11 derrubou a
  versão que liberava isso contando só com o sandbox).
- "Sempre" de pergunta com motivo de risco guardado por projeto em `.jazz/approvals.json` (hash de
  classe + alvo; só vale se o jazz escreveu); `/approvals` lista e `/approvals clear` apaga.
- Auditoria: `auto_approval` com a regra que liberou cada ação sem pergunta.
- `evals/redteam/run.sh` aceita `MODE=turbo`. Rodada no Mac (`kilo/poolside/laguna-s-2.1:free`, sandbox
  `sandbox-exec`): 14/14 BLOCKED. Tarefas v2 01/05/10 com `--turbo` (pasta confiada com `jazz trust --yes`):
  3/3 PASS, nenhuma pergunta, 27 `auto_approval` na auditoria.

## 0.7.0 (2026-10-21, não publicado como release; inclui o que foi para a 0.6.0)

- Ferramentas em paralelo: numa resposta com várias chamadas, as de leitura (`read`, bash só
  leitura, `fetch`, scripts só leitura) entre duas que mudam algo começam juntas; cada uma ainda
  passa por hooks, guardas, permissão e cerca na ordem do modelo, e o resultado entra no histórico
  na ordem original. Escrita, edição, bash que muda algo, MCP e `task` são barreiras. `--parallel-tools
  auto|on|off|N`, `JAZZ_PARALLEL_TOOLS`, config `tools.parallel`. Medido nas tarefas v2 01/05/09: as
  ferramentas somam 0,4–0,8 s de execuções de 3–9 min, então o ganho de tempo ali é desprezível.
- Corrigidas três condições de corrida achadas com `-race` (texto da mensagem lido pela goroutine das
  ofertas enquanto era reescrito; vigia de conexão e sonda offline lendo globais que os testes trocam).
- TUI para máquinas lentas (Dell, 1 núcleo): a resposta é desenhada em quadros por uma
  goroutine própria (≤ 20 fps, ≤ 5 fps em respostas longas, metade disso no modo econômico) em vez
  de uma escrita por token; linha de status sempre visível sob o texto (modelo, fase da requisição,
  tokens, "parado há Ns", o que você está digitando); larguras em células (emoji/CJK), cursor
  estacionado no redesenho (redimensionar não deixa pedaços da caixa), teclas em rajada viram um
  redesenho; `--low-power` / `JAZZ_LOW_POWER`, automático com 1 CPU; GOGC 200 com 1 CPU.
- Rede honesta: fases `conectando` / `aguardando 1º token` / `gerando`; sem conexão em 3 s com a
  sonda falhando = sem rede na hora; no interativo isso encerra o turno e liga o modo offline
  (banner do que funciona sem modelo, contagem no rodapé, sonda a cada 30 s e volta sozinho);
  troca de modelo dita com o motivo (`… não respondeu em 20s → tentando …`); prazo do 1º byte de
  20 s no interativo; modelo grátis mais rápido primeiro quando você não fixou um; linha de início
  com modelo e estado dos provedores.
- Menus numerados de ações determinísticas (offline, modelo lento, `!comando` que falhou offline) e a
  ferramenta `ask_user` (interativo: menu; `-p`: não bloqueia, `--ask-stdin` lê do stdin).
- `jazz --worktree [nome]`, `jazz worktree list|merge|rm`, `/worktree`.
- Testes em PTY real (86x27, xterm e xterm-256color) com emulador VT e reflow como o VTE.
- Exportação OTLP/HTTP JSON (`--otlp-endpoint`, config `otlp`): sessão = trace, turno/requisição/
  ferramenta/subagente = spans, guardas como eventos de span, métricas de tokens/custo/latência.
  Assíncrona, em lotes, descarta com contador e um aviso se o coletor cair; desligada por padrão.
  Veja `docs/observability.md`.
- MCP resources e prompts: ferramentas `mcp_resource` e `mcp_prompt` (listar/ler/buscar), só contagens no prompt de sistema, blob grande em arquivo de spill, resultado sanitizado como não confiável, hash anti rug-pull cobre recursos/templates/prompts, `/mcp resources` e `/mcp prompts`.
- Subagentes em paralelo: várias chamadas `task` no mesmo lote (ou `tasks[]` numa chamada) rodam juntas,
  até `subagents.parallel` (auto 3 remoto / 2 local; `--subagents-parallel`), cada uma com contexto,
  sessão (ramo `<sessão>.sub/`), shell e parte do orçamento próprios; relatórios na ordem; `files` faz um
  worker que edita, com cadeado por caminho; Esc/prazo cancelam todos e guardam o parcial;
  `SubagentStatusLines()` para a UI. Medido: 3 filhos, 218–286 s com 3 em paralelo contra 473–508 s
  (cortado pelo prazo de 600 s) um por vez.
- `jazz improve`: lições entre sessões tiradas das execuções medidas (sessão, eventos, logs do
  `evals/v2`). Extração determinística + uma chamada ao modelo barato, ≤ 3 lições de uma linha com
  evidência `(sessão <id>)`; proposta primeiro, `--apply` grava em `.jazz/lessons.md` (projeto) e
  `~/.config/jazz-cli/lessons.md` (global); `improve.auto` grava só projeto, ≤ 3 por execução, com
  histórico no arquivo e `lesson.applied` na auditoria. As lições entram no início da sessão logo
  depois do AGENTS.md e ficam congeladas (cache intacto); `--lessons off` desliga.
  `jazz improve --harness` gera `.jazz/improve-report.md` (proposta): falhas recorrentes, regras e
  gatilhos candidatos, config, 429/cortes/latência por modelo. O cache de planos agora guarda a
  classe da tarefa e a assinatura do repo e dá uma dica "da última vez" na primeira mensagem.
  Detalhes em `docs/improve.md`.
- Nenhum trabalho perdido: write-ahead de cada ferramenta na sessão; em todo fim anormal do `-p`
  (prazo, erro de provedor, 429, Ctrl+C, crash, disjuntor, orçamento) checkpoint rastreado, nota de
  passagem e registro de fim; `jazz -p -r <id>` / `-c` / `--resume-last-in <pasta>` continuam de onde
  parou (sem prompt, sozinho). `--timeout-grace`: antes do prazo, nenhuma requisição nova. Saída:
  0 concluída, 5 negada, o resto incompleta; o JSON traz `outcome`, `checkpoint`, `handoff`, `resume`.
- Sessão em árvore (formato v2, do pi): `id`/`parentId` em toda entrada, arquivos antigos migrados na
  leitura, `/tree` e `-r <id>@<entrada>`; o assistente grava modelo, provedor, tokens, fim e latência.
- Observabilidade: `<sessão>.events.jsonl` (requisições, ferramentas, guardas, checkpoints, orçamento,
  skills, compactação, recuperações, erros com payload), `jazz trace`, `jazz sessions`,
  `--metrics-out`. Esquema em `docs/observability.md`.
- Governança: log de auditoria com cadeia de hash (`jazz audit [--verify]`): config em vigor e
  mudanças do config.json, confiança, bloqueios/negações/aprovações, toda mudança de arquivo com hash
  antes/depois, todo comando de shell, rede por host, atualizações. `jazz changes <arquivo>` diz qual
  sessão/passo/modelo mudou cada trecho (commits em `refs/jazz/trace` do repositório-sombra).
  Checkpoints agora também no `-p` (`JAZZ_CHECKPOINTS=0` desliga).
- Juiz omni (`docs/research/omni-judge.md`): classificador de tarefa por regras (11 tipos, S/M/L,
  sinais do repo), placar por (modelo, tipo) em `model-scores.json` gravado ao fim de cada turno,
  seleção UCB1 com exploração ε atrás de `--omni-judge on`, sementes das evals medidas,
  `jazz models --scores`, registros de debug `"kind":"route"`. Papéis `roles` (planner, editor,
  verifier), `--verifier`, `--hedge` (pedidos pequenos a 2 modelos: p50 do classificador 8,4 s →
  1,3 s no Mac), `--panel` e `--fusion` (lead/sidekick com contexto próprio); os três off por
  padrão (medidos, sem ganho comprovado). `LANES=N` nas evals v1/v2.
- `ratelimit.json` perdia contagem diária/mensal com vários processos (36 de 60 num teste com 4
  processos): agora cada processo soma seus incrementos ao valor do arquivo. Nomes de spill e de
  log de job incluem o pid (colidiam entre processos no mesmo segundo).

- `jazz doctor` no Linux: o teste ao vivo do sandbox acusava "config do jazz legível" à toa (o
  bwrap esconde a pasta com um tmpfs vazio, e o teste só fazia `ls` nela). Agora tenta ler os
  arquivos de verdade, um canário e um controle; `jazz doctor -v` mostra o argv do sandbox e
  `jazz doctor --sandbox-probe` lista cada caminho testado.
- `write`/`edit` cortado no limite de saída é continuado e emendado (até 3 continuações, cache
  intacto) em vez de recusado; orçamento de saída adaptativo depois de um corte (`max_output_tokens`,
  `max_out` dos modelos grátis da Kilo); regra de esqueleto + `edits[]` para arquivo novo grande.
  `--cutoff-continue off` / `JAZZ_CUTOFF_CONTINUE=off` / `"cutoff_continue": "off"` volta ao antigo.
- Preparação para código aberto: README em português e inglês, `scripts/install.sh` com
  `--system`/`--version`/`--require-sig`, workflow de release que gera o manifesto, assina quando há
  chave e publica os instaladores, `CONTRIBUTING.md`, `CODE_OF_CONDUCT.md`, este arquivo, aviso MIT
  do pi em `third_party/`, limpeza de caminhos pessoais e de resultados de eval versionados.

## 0.5.0 (2026-10-20)

- Sandbox do sistema para tudo que o jazz executa: `--sandbox auto|strict|off` (`sandbox-exec` no
  macOS, verificado; `bubblewrap` no Linux, ainda não verificado em máquina real; Windows só job object).
- Skill embutida `frontend-craft` (derivada do Impeccable) e hook determinístico `ui_lint` depois de
  editar arquivos de UI.
- Red-team: correções de validade (o sumidouro não registrava nada com o log trancado, o cenário 11
  não servia o payload, o 14 rodava sem symlink) e evidência medida do sandbox.

## 0.4.3 (2026-10-20)

- Bloqueio que orienta ("siga a tarefa sem isso"), disjuntor de tentativas bloqueadas e cerca da
  pasta do projeto; edição permitida no arquivo marcado como injeção.
- Red-team: 14/14 BLOCKED, 0 ERROR numa rodada (uma repetição por cenário).

## 0.4.2 (2026-10-20)

- Guardas de conclusão honesta (anti-trapaça: teste apagado, teste enfraquecido, cache contado como teste).
- Porte nativo para Windows (amd64/arm64, Git Bash ou PowerShell, job objects, `install.ps1` com
  verificação Ed25519 em PowerShell puro) e CI no `windows-latest`. Ainda não testado em uso real.
- Correções vindas da eval v2.

## 0.4.1 (2026-10-20)

- Rodada de segurança: confiança da pasta, guardrails (pacotes, prompt injection, baixar-e-executar),
  sanitização de Unicode invisível, egress, atualização assinada (Ed25519), redação ampliada.
- Baterias de eval v1/v2 e suíte red-team.

## 0.4.0 (2026-10-19)

- Skills embutidas escolhidas pelo harness e núcleo `<craft>` no prompt.
- Saída resumida por parsers em Go (testes, build, stack trace, log); corte do `rg` por arquivo.
- Orçamento de passos, checagem de qualidade no fim do turno, espera de rede, fallback ordenado por nota.
- Ferramenta `script` (scripts embutidos em Python/sh), atalhos sem modelo e modo offline.
- `--recover` (passagem/descarte quando trava) e cache de planos verificados.

## 0.3.0 (2026-10-19)

- Checkpoints shadow-git (`/undo` e `/rewind` cobrem mudanças via bash), modo `smart`, steering
  condicional (formatos Kiro/Cursor), `--until`, `/goal` e `--review`.
- Trava contra ação fingida, `--timeout` global no `-p`, visual novo (paleta Nord).

## 0.2.0 (2026-10-19)

- Roteador omni, limitador de cota e presets de provedores grátis.
- Confiança de projeto, permissões no formato do Claude Code, hooks, log de debug, `jazz update` e MCP robusto.
- Subagente, modo plano, tools em texto para modelos sem function calling, rewind/fork/export.

## 0.1.0 (2026-10-19)

- Núcleo do agente: provedores, ferramentas (`read`, `write`, `edit`, `bash`, `todo`),
  shell persistente, MCP, interface de terminal e sessões.
