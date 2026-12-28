package views

import (
	"fmt"
	"time"

	"github.com/thiagoa261/container-control/internal/store"
)

type TokenForm struct {
	Name   string
	Access string
	Error  string
}

// Connection tem o token e a configuração pronta para cada programa.
type Connection struct {
	Address    string
	Token      string
	ClaudeCode string
	VSCode     string
}

func NewConnection(address, token string) Connection {
	return Connection{
		Address: address,
		Token:   token,
		ClaudeCode: fmt.Sprintf(
			`claude mcp add --scope user --transport http container-control %s --header "Authorization: Bearer %s"`,
			address, token),
		VSCode: fmt.Sprintf(`{
  "inputs": [
    {
      "id": "container-control",
      "type": "promptString",
      "description": "Token do Container Control",
      "password": true
    }
  ],
  "servers": {
    "container-control": {
      "type": "http",
      "url": "%s",
      "headers": {
        "Authorization": "Bearer ${input:container-control}"
      }
    }
  }
}`, address),
	}
}

func accessName(token store.Token) string {
	if token.FullAccess {
		return "Controle total"
	}

	return "Só leitura"
}

func lastUse(token store.Token, now time.Time) string {
	if token.LastUsedAt == nil {
		return "Nunca usado"
	}

	return "Usado " + Elapsed(*token.LastUsedAt, now)
}
