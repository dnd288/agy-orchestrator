package main

import (
	"fmt"

	"agy-orchestrator/internal/playbook"
)

func runValidate(args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("usage: ao validate <playbook.yaml> [...]")
	}
	for _, p := range args {
		pb, err := playbook.LoadFile(p)
		if err != nil {
			return err
		}
		fmt.Printf("OK  %-45s (id=%s, version=%s, stages=%d, roles=%d)\n",
			p, pb.ID, pb.APIVersion, len(pb.Stages), len(pb.Roles))
	}
	return nil
}
