# Agents

O Agents reúne prompts, skills e o CLI `agent-init`, que instala a configuração dos agentes e o sincronizador de issues do GitHub em outros projetos.

## Requisitos

- `curl` (Linux/WSL/macOS) ou PowerShell (Windows) para instalação rápida via binário pré-compilado
- [GitHub CLI (gh)](https://cli.github.com/) instalado e autenticado apenas para usar o script `scripts/sync-issues.sh` (não é necessário para `agent-init update`)
- [Go](https://go.dev/doc/install) instalado (1.23+) apenas se preferir compilar via `go install`

## Instalação

### Instalação rápida (recomendado)

**Linux / WSL / macOS:**

```sh
curl -fsSL https://raw.githubusercontent.com/Wather17/Agents/main/install.sh | sh
```

O script verifica o SHA-256 automaticamente antes de instalar em `~/.local/bin/agent-init` (ou `${XDG_BIN_HOME}`). Para inspecionar antes de executar, baixe o arquivo `install.sh` primeiro. Variáveis opcionais: `AGENT_INIT_VERSION` (ex.: `v0.8.0`) e `AGENT_INIT_INSTALL_DIR`.

**Windows (PowerShell):**

```powershell
irm https://raw.githubusercontent.com/Wather17/Agents/main/install.ps1 | iex
```

O script verifica o SHA-256 automaticamente antes de instalar em `%LOCALAPPDATA%\Programs\agent-init\agent-init.exe` e adiciona o diretório ao `PATH` do usuário de forma idempotente. Variáveis opcionais: `$env:AGENT_INIT_VERSION`, `$env:AGENT_INIT_INSTALL_DIR` e `$env:AGENT_INIT_NO_PATH_UPDATE=1`.

### Via Go (alternativa)

```bash
go install github.com/Wather17/Agents/cmd/agent-init@latest
go install github.com/Wather17/Agents/cmd/agent-init@vX.Y.Z
```

Substitua `vX.Y.Z` por uma tag publicada para fixar a versão. O caminho do módulo raiz fica disponível a partir da primeira release com tag na raiz. Em um checkout, execute `go install ./cmd/agent-init`. O Go grava o executável em `$GOBIN` ou, por padrão, em `$GOPATH/bin`.

### Binário pré-compilado

Baixe `checksums.txt` e o binário da mesma versão. [GitHub Releases](https://github.com/Wather17/Agents/releases)

| Plataforma | Arquivo |
|------------|---------|
| Linux AMD64 | `agent-init-linux-amd64` |
| Linux ARM64 | `agent-init-linux-arm64` |
| macOS AMD64 (Intel) | `agent-init-darwin-amd64` |
| macOS ARM64 (Apple Silicon) | `agent-init-darwin-arm64` |
| Windows AMD64 | `agent-init-windows-amd64.exe` |

No Linux, rode `sha256sum --ignore-missing -c checksums.txt` no diretório do download e confira o `OK` ao lado do arquivo baixado. Para Linux AMD64, instale com `install -D -m 0755 agent-init-linux-amd64 ~/.local/bin/agent-init`. Use o arquivo ARM64 no comando quando essa for a arquitetura.

No macOS, rode `shasum -a 256 --ignore-missing -c checksums.txt` no diretório do download e instale com `install -m 0755 agent-init-darwin-arm64 ~/.local/bin/agent-init` (ou `agent-init-darwin-amd64` em Macs Intel). Downloads feitos via `curl` não recebem o atributo `com.apple.quarantine`; se baixar pelo navegador, remova a quarentena com `xattr -d com.apple.quarantine ~/.local/bin/agent-init`.

No Windows, confira o SHA-256 no PowerShell.

```powershell
$file = 'agent-init-windows-amd64.exe'
$expected = (Get-Content checksums.txt | Where-Object { $_ -match '  agent-init-windows-amd64\.exe$' }) -split '\s+' | Select-Object -First 1
if ((Get-FileHash $file -Algorithm SHA256).Hash -ne $expected) { throw 'SHA-256 divergente' }
```

Após a verificação, salve o binário como `agent-init.exe` em um diretório que esteja no `PATH`. Rode `agent-init version` para conferir a versão instalada.

## Atualizando

Em Linux/WSL, macOS e Windows, `agent-init update` (e `agent-init upgrade`) consulta diretamente a API pública do GitHub via HTTPS (sem exigir `gh`), compara a versão instalada com a última release estável, baixa os artefatos da tag consultada, verifica o SHA-256 e substitui o executável. Um build local identificado como `dev` pode adotar a release estável pelo mesmo comando. Caso atinja o limite de taxa anônimo da API, defina `GITHUB_TOKEN` ou `GH_TOKEN` no ambiente (ou use `agent-init upgrade --no-self-update`).

No Windows, a substituição do executável em execução usa rename-aside (`agent-init.exe` → `agent-init.exe.old`, ou `agent-init.exe.<pid>.old` se um backup anterior ainda estiver em uso), com rollback imediato caso a troca falhe e limpeza de melhor esforço dos arquivos `.old` na execução seguinte. Em diretórios protegidos (ex.: `C:\Program Files`) ou se houver bloqueio persistente de antivírus, feche o CLI e atualize manualmente como fallback: verifique o SHA-256 do novo binário e substitua o `agent-init.exe` instalado (`Get-Command agent-init.exe` mostra o caminho atual).

O comando `agent-init version` exibe a versão do build de release ou a versão do módulo registrada pelo Go. Builds locais sem versão identificável exibem `dev`.

## Uso

Dentro do repositório que você quer configurar, execute:

```bash
agent-init
```

Por padrão, o template `antigravity` é usado. `gemini` continua aceito como alias compatível. O comando instala:

- `GEMINI.md`, `AGENTS.md` ou `CLAUDE.md` — prompt de persona e workflow
- Skills com frontmatter no formato `<nome>/SKILL.md`
  - antigravity/gemini e codex: `.agents/skills/<nome>/SKILL.md`
  - opencode: `.opencode/skill/<nome>/SKILL.md` para as mesmas cinco skills (descoberta nativa pelo opencode)
  - claude: `.claude/skills/<nome>/SKILL.md`
- `scripts/sync-issues.sh` — script de sincronização de issues do GitHub
- `.agent-init.json` — manifesto com schema versionado que registra os agentes instalados
- Atualiza o `.gitignore` para ignorar apenas backups locais (`.agent-init-backups/`) e as issues sincronizadas (`issues/`), migrando entradas legadas de versões anteriores
- Cria um commit com Conventional Commit

O CLI distribui `refine-issues` para especificar tarefas, `audit-issues` para buscar problemas, `autonomous-batch` para executar a fila sequencialmente, `swarm-autonomous-batch` para coordenar execução paralela com subagentes/swarm e `project-docs` para registrar informações verificadas junto ao código.

### O que é commitado

Os arquivos de configuração, skills e manifesto passam a fazer parte da arquitetura versionada do repositório (facilitando worktrees isolados e colaboração). O commit gerado pelo CLI inclui:

- `GEMINI.md`, `AGENTS.md` ou `CLAUDE.md`
- Skills (`<skills>/<nome>/SKILL.md` conforme o template)
- `.agent-init.json`
- `.gitignore`
- `scripts/sync-issues.sh`
- `docs/README.md`, quando criado pela própria instalação

### O que fica ignorado

Apenas os artefatos locais transitórios abaixo ficam no `.gitignore` gerenciado pelo CLI:

- `.agent-init-backups/`
- `issues/`

As novas regras são relativas ao diretório do `.gitignore` da instalação (ancoradas com `/`). Durante `agent-init` e `agent-init upgrade`, regras legadas que ignoravam prompts, skills ou `.agent-init.json` são removidas automaticamente sem tocar nas regras customizadas do projeto. Para revisar uma regra antiga em subdiretório, use `git check-ignore -v -- subdir/AGENTS.md`.

O `upgrade` remove automaticamente arquivos legados de versões anteriores, incluindo os flats `.agents/skills/*.md`, o agente `agents/issue-architect.md` e `.opencode/agent/issue-architect.md`.

### Documentação do projeto

Quando `docs/` está ausente, a instalação cria um índice em `docs/README.md`, respeitando as regras de Git ignore do projeto. Use `--no-commit` para criar o índice sem commit automático. Reinstalações, instalações de outro agente e `--force` preservam a pasta existente.

Em projetos já configurados, `agent-init upgrade` entrega a skill `project-docs`. Ao implementar uma mudança, use a skill para registrar exemplos que possam ser executados, decisões e casos de borda confirmados. A skill reaproveita a página da área e acompanha a implementação no mesmo PR.

### Memória local nos prompts

Adicione notas entre os marcadores da seção **Memória local do projeto**, no fim de `AGENTS.md`, `GEMINI.md` ou `CLAUDE.md`. Guarde fatos confirmados e restrições duradouras. Use a documentação do projeto para procedimentos e explicações.

O upgrade e a reinstalação com `--force` preservam o conteúdo entre os marcadores. Ao substituir um prompt antigo sem a seção, o CLI exibe o caminho de uma cópia integral em `.agent-init-backups/`, ignorada pelo Git. Consulte essa cópia e mova as notas relevantes para o novo bloco. Se um marcador estiver ausente, duplicado ou fora de ordem, corrija o par no arquivo indicado antes de repetir o comando.

### Templates disponíveis

| Template   | Arquivo instalado | Convenção    |
|------------|-------------------|--------------|
| `antigravity` | `GEMINI.md` | Antigravity |
| `gemini` | `GEMINI.md` | Alias de `antigravity` |
| `opencode` | `AGENTS.md` | OpenCode |
| `codex` | `AGENTS.md` | Codex |
| `claude` | `CLAUDE.md` | Claude Code |

Codex e OpenCode compartilham um `AGENTS.md` independente do host, mas mantêm skills em seus diretórios nativos. Para instalar vários agentes no mesmo repositório, execute o comando uma vez para cada alvo; o manifesto e os arquivos compartilhados são atualizados de forma idempotente.

## Flags

| Flag          | Padrão    | Descrição                                      |
|---------------|-----------|------------------------------------------------|
| `--agent`     | `antigravity` | Template do agente a ser instalado          |
| `--path`      | `.`       | Caminho do repositório alvo                    |
| `--force`     | `false`   | Sobrescreve arquivos existentes                |
| `--no-commit` | `false`   | Não cria o commit automaticamente              |

## Comandos

| Comando             | Descrição                                    |
|---------------------|-----------------------------------------------|
| `agent-init`        | Instala o template padrão no repo atual       |
| `agent-init update` | Atualiza o CLI para a última versão           |
| `agent-init upgrade`| Verifica a versão do CLI e aplica os templates aos agentes instalados |
| `agent-init upgrade --no-self-update` | Aplica os templates do executável instalado |
| `agent-init upgrade --recursive` (`-r`) | Descobre e atualiza múltiplos repositórios gerenciados |
| `agent-init upgrade --dry-run` | Simula o upgrade sem alterar arquivos nem commitar |
| `agent-init version`| Exibe a versão e os metadados do build        |

### `agent-init upgrade`

Use esse comando quando os templates de prompt (`GEMINI.md`, `AGENTS.md`) forem atualizados no repo `Agents` e você quiser propagar essas mudanças para seus projetos:

```bash
agent-init upgrade
```

O que ele faz:
- Consulta a release estável quando a versão instalada é identificável. Quando há troca, relança o CLI uma vez para aplicar os templates.
- Atualiza os prompts e arquivos auxiliares já existentes no repo
- Instala as skills ausentes dos agentes registrados em `.agent-init.json` quando o prompt correspondente existe
- Não instala um novo template de agente (`GEMINI.md`, `AGENTS.md` ou `CLAUDE.md`)
- Atualiza `scripts/sync-issues.sh` automaticamente quando o arquivo não foi alterado localmente (comparando com o hash em `.agent-init.json` v2); se houver edição local ou ausência de hash prévio, preserva e exige `--force-shared`
- Atualiza o `.gitignore` e cria um commit se for um repo git

Para atualizar também o arquivo compartilhado `scripts/sync-issues.sh` em uma única operação, use:

```bash
agent-init upgrade --force-shared
```

Essa opção atualiza o sincronizador mesmo quando ele foi customizado, mas mantém o comportamento de `upgrade` para prompts e skills. O comando `agent-init --force` continua sobrescrevendo todos os arquivos do agente selecionado.

Na primeira atualização sem manifesto, o CLI migra `GEMINI.md` como `antigravity` e `AGENTS.md` como `opencode` quando o conteúdo corresponde a um template reconhecido. Se a origem do prompt for ambígua, o CLI informa o caminho e preserva o arquivo. Para adotar um prompt customizado, guarde uma cópia e execute `agent-init --agent <agente> --force` quando quiser substituir os arquivos pelo template do Agents.

Se a consulta ou a atualização do CLI falhar, o comando avisa e aplica os templates do executável instalado. Builds `dev` aplicam diretamente os templates locais. Use `agent-init upgrade --no-self-update` para aplicar os templates sem consulta ao GitHub. A saída do upgrade informa a versão usada.

## Releases

As releases do módulo raiz usam tags SemVer no formato `vMAJOR.MINOR.PATCH`, como `v1.2.3`. As versões anteriores continuam associadas às tags `agent-init/v*` e são ignoradas ao calcular a próxima versão.

**Via GitHub Actions (recomendado, a partir de `main`):**

```bash
# Simular o próximo SemVer a partir dos Conventional Commits (sem criar tag ou release)
gh workflow run release.yml -f dry_run=true

# Publicar calculando automaticamente o bump (auto | patch | minor | major)
gh workflow run release.yml -f bump=auto

# Publicar com override explícito de versão
gh workflow run release.yml -f version=v1.2.3
```

O workflow calcula a versão em `.github/scripts/next-version.sh`, valida o build e os smoke tests nos três sistemas operacionais, cria a tag anotada com `GITHUB_TOKEN` (sem re-disparar o gatilho de push) e publica a release.

**Via push manual de tag (alternativa):**

```bash
git tag -a v1.2.3 -m "release: agent-init v1.2.3"
git push origin v1.2.3
```

A CI e a release usam a mesma receita em `.github/scripts/build-release.sh`. O workflow confere SHA-256 dos cinco binários e testa a versão e a instalação em Linux AMD64, macOS ARM64 e Windows AMD64. A release publica os artefatos já validados junto ao `checksums.txt` usado por `agent-init update`.

## Workflow Autônomo

O arquivo de prompt e a skill `autonomous-batch` orientam a IA a:

- Sincronizar e classificar as issues em worktree isolado, preservando o checkout de origem.
- Priorizar issues prontas por dependências, prioridade, risco e escopo.
- Executar uma issue por vez, mantendo branches, commits e PRs atômicos.
- Fazer merge em `main` somente depois dos critérios de aceite, validação local e do gate da Política de CI e Bootstrap (`PASSED`, ou exceção `NOT_CONFIGURED`/`NOT_APPLICABLE` comprovada e registrada; `UNAVAILABLE`/`FAILED` sempre bloqueiam).
- Bloquear issues incompletas sem interromper as demais do lote.
- Continuar até não haver mais issues prontas.
- `swarm-autonomous-batch`: coordena múltiplos workers com worktrees isolados e agrupamento de dependências (máximo padrão de 3 workers).

## Exemplos

```bash
# Instalar o template padrão (antigravity) no diretório atual
agent-init

# Instalar o template do OpenCode
agent-init --agent opencode

# Instalar Codex e Claude Code no mesmo repositório
agent-init --agent codex
agent-init --agent claude

# Instalar em outro diretório
agent-init --path /caminho/para/repo

# Sobrescrever arquivos existentes
agent-init --force

# Instalar sem criar commit automaticamente
agent-init --no-commit

# Atualizar o CLI
agent-init update

# Exibir a versão instalada
agent-init version

# Atualizar os prompts instalados no repo atual
agent-init upgrade

# Atualizar prompts, skills e o sincronizador compartilhado
agent-init upgrade --force-shared

# Simular atualização em lote na pasta pai (profundidade padrão 3)
agent-init upgrade --recursive --dry-run

# Atualizar todos os repositórios gerenciados até profundidade 2
agent-init upgrade -r --depth 2 --path ~/projetos
```

No modo `--recursive` (`-r`), o CLI atualiza o próprio binário uma única vez, ignora `.git`, `node_modules`, `vendor`, `dist`, `.worktrees`, `.claude/worktrees` e worktrees secundários (`.git` como arquivo), pula repositórios de terceiros sem manifesto nem marcadores do framework e preserva sem alterar qualquer repositório com working tree suja.

## Repositórios que não são git

Se o diretório alvo não for um repositório git, o CLI ainda instala os arquivos e atualiza o `.gitignore`, mas pula a etapa de commit. Use `--no-commit` para forçar esse comportamento mesmo em repositórios git.

## Desenvolvimento

```text
Agents/
├── assets.go                  # Embed direto de AGENTS.md, skills e scripts/sync-issues.sh
├── cmd/agent-init/            # CLI e testes
├── internal/
│   ├── git/                   # Operações Git
│   ├── installer/             # Instalação e upgrade
│   └── templates/
│       ├── docs/README.md     # Índice inicial opcional para projetos sem docs/
│       └── sync-issues_test.sh
├── .agents/skills/            # Skills canônicas do framework
├── .github/workflows/         # CI e release
├── scripts/sync-issues.sh     # Sincronizador canônico de issues
├── AGENTS.md                  # Prompt canônico do framework
└── go.mod
```

Execute as verificações a partir da raiz.

```bash
test -z "$(gofmt -l .)"
go vet ./...
go test -race ./...
go build ./cmd/agent-init
bash -n scripts/sync-issues.sh
bash -n internal/templates/sync-issues_test.sh
bash internal/templates/sync-issues_test.sh
```

Os arquivos na raiz (`AGENTS.md`, `.agents/skills/*/SKILL.md` e `scripts/sync-issues.sh`) são a fonte única embutida diretamente pelo `agent-init` via `assets.go`, sem cópias duplicadas.

### Cobertura Go

Para reproduzir a medição da CI a partir da raiz, rode os testes com o detector de corridas e confira a linha `total:`.

```bash
profile="$(mktemp)"
go test -count=1 -race -covermode=atomic -coverpkg=./... -coverprofile="$profile" ./...
go tool cover -func="$profile"
```

O total também aparece no resumo da CI. Execute `bash internal/templates/sync-issues_test.sh` para verificar o sincronizador Bash em separado.

## Adicionando novos templates

Para adicionar um novo template de agente:

1. Use o prompt canônico `AGENTS.md` (ou adicione um recurso dedicado em `assets.go` caso exija arquivo próprio).
2. Declare o novo agente em `internal/templates/templates.go`.
3. Declare os arquivos em `FilesFor()` (`Shared: true` apenas para arquivos compartilhados preservados no `upgrade`).
4. Adicione testes em `internal/templates/templates_test.go` e `internal/installer/installer_test.go`.
5. Atualize este README com o novo template.
