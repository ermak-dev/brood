package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"

	"brood.dev/go/brood/server"
	"brood.dev/go/brood/store"
)

// cmdFixture: export печатает фикстуру установки из текущей базы, apply
// читает её из stdin и вставляет в базу.
func cmdFixture(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	var project, swarm string
	if len(args) == 3 && args[0] == "export" && args[1] == "--swarm" {
		var ok bool
		project, swarm, ok = strings.Cut(args[2], "/")
		if !ok || project == "" || swarm == "" || strings.Contains(swarm, "/") {
			fmt.Fprintln(stderr, "brood fixture: select a swarm as PROJECT/SWARM")
			return 1
		}
	} else if len(args) != 1 || (args[0] != "export" && args[0] != "apply") {
		fmt.Fprintln(stderr, "brood fixture: expected export [--swarm PROJECT/SWARM] or apply")
		return 1
	}
	cfg, err := server.LoadConfigEnv()
	if err != nil {
		fmt.Fprintf(stderr, "brood fixture: %s\n", err)
		return 1
	}
	ctx := context.Background()
	st, err := store.Open(ctx, cfg.DBPath)
	if err != nil {
		fmt.Fprintf(stderr, "brood fixture: %s\n", err)
		return 1
	}
	defer st.Close()
	if args[0] == "export" {
		var f store.Fixture
		if swarm != "" {
			f, err = st.ExportFixtureForSwarm(ctx, project, swarm)
		} else {
			f, err = st.ExportFixture(ctx)
		}
		if err != nil {
			fmt.Fprintf(stderr, "brood fixture: %s\n", err)
			return 1
		}
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(f); err != nil {
			fmt.Fprintf(stderr, "brood fixture: %s\n", err)
			return 1
		}
		return 0
	}
	data, err := readFixture(stdin)
	if err == nil {
		err = applyFixture(ctx, st, data)
	}
	if err != nil {
		fmt.Fprintf(stderr, "brood fixture: %s\n", err)
		return 1
	}
	fmt.Fprintln(stdout, "fixture applied")
	return 0
}

func applyFixture(ctx context.Context, st *store.Store, data []byte) error {
	f, err := store.DecodeFixture(data)
	if err != nil {
		return err
	}
	return st.ApplyFixture(ctx, f)
}

func readFixture(r io.Reader) ([]byte, error) {
	const limit = 1 << 20
	data, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err == nil && len(data) > limit {
		return nil, errors.New("fixture exceeds 1 MiB")
	}
	return data, err
}
