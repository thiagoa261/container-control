# 🏗️ Container Control

Painel web para gerenciar os containers Docker de um servidor **sem usar o terminal**. Permite acompanhar o estado e os logs em tempo real, iniciar, parar, reiniciar e recriar containers, além de agendar a interrupção e a retomada automática de cada um, em dias e horários definidos.

## ✨ Funcionalidades

- **Visão do servidor** — Todos os containers, agrupados por projeto e atualizados em tempo real
- **Ações** — Iniciar, parar, pausar, reiniciar e recriar
- **Agendamento** — Interrupção e retomada automáticas em dias e horários definidos
- **Logs ao vivo** — Direto na tela do container
- **Login em dois fatores** — Opcional, com app autenticador
- **Histórico** — O que foi feito, quando e por quem
- **Acesso por MCP** — Use o painel pelo Claude Code, VS Code ou outro programa de IA

## 🛠️ Tech Stack

| Camada   | Tecnologia                       |
| -------- | -------------------------------- |
| Frontend | **HTMX 2**, templ, TailwindCSS 4 |
| Backend  | **Go**                           |
| Banco    | **SQLite**                       |
| MCP      | **SDK oficial para Go**          |
| Deploy   | **Docker**                       |

## 🚀 Começando

Copie o `.env.example` para `.env` e preencha:

| Variável         | Descrição                             |
| ---------------- | ------------------------------------- |
| `ADMIN_USER`     | Usuário do painel                     |
| `ADMIN_PASSWORD` | Senha, com no mínimo 12 caracteres    |
| `ENCRYPTION_KEY` | Gere com `openssl rand -hex 32`       |

Suba o painel:

```bash
docker compose up -d --build
```

### Desenvolvimento, sem Docker Compose

Precisa do [Go](https://go.dev/) >= 1.27.5 e do `.env` preenchido.

```bash
sh scripts/build.sh               # gera as telas e o CSS (no Windows, pelo Git Bash)
go run ./cmd/container-control    # http://localhost:3000
```

Para ver só as telas, com dados mockados:

```bash
go run ./cmd/demo                 # http://127.0.0.1:8099
```

## 🤖 Usar com uma IA (MCP)

1. Em **Conta**, ligue o login em dois fatores.
2. Clique em **Gerar token** e escolha a permissão.
3. Copie o token e a configuração pronta para o Claude Code ou o VS Code. O token aparece uma única vez.

| Permissão          | O que a IA pode fazer                                                                |
| ------------------ | ------------------------------------------------------------------------------------ |
| **Só leitura**     | Ver containers, logs, agenda e histórico                                             |
| **Controle total** | Também iniciar, parar, pausar, reiniciar e recriar containers, além de mudar a agenda |

Ela não apaga containers, imagens nem volumes, e não roda comandos. Para outros programas, o endereço é `https://seu-dominio/mcp`, com o cabeçalho `Authorization: Bearer <token>`.
