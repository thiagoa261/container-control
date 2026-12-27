package docker

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/moby/moby/client"
)

func TestUnreachableDocker(t *testing.T) {
	api, err := client.New(client.WithHost("tcp://127.0.0.1:1"))
	if err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	if _, err := (&Client{api: api}).List(ctx); !errors.Is(err, ErrUnavailable) {
		t.Errorf("erro = %v", err)
	}
}
