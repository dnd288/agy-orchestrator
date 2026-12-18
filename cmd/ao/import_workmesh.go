package main

import (
	"flag"
	"fmt"
	"os"

	"gopkg.in/yaml.v3"

	"agy-orchestrator/internal/playbook"
)

func runImportWorkmesh(args []string) error {
	fs := flag.NewFlagSet("import-workmesh", flag.ContinueOnError)
	outPath := fs.String("out", "", "Write converted ao/v1 YAML to file (prints to stdout if empty)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() == 0 {
		return fmt.Errorf("usage: ao import-workmesh [--out dest.yaml] <workmesh-playbook.yaml>")
	}
	raw, err := os.ReadFile(fs.Arg(0))
	if err != nil {
		return err
	}
	pb, notes, err := playbook.ImportWorkmeshPlaybook(raw)
	if err != nil {
		return err
	}
	if *outPath != "" {
		if err := playbook.SaveFile(*outPath, pb); err != nil {
			return err
		}
		fmt.Fprintf(os.Stderr, "Converted %s -> %s (%d migration note(s))\n", fs.Arg(0), *outPath, len(notes))
		for _, n := range notes {
			fmt.Fprintf(os.Stderr, "  - %s\n", n)
		}
		return nil
	}
	outBytes, _ := yaml.Marshal(&pb)
	fmt.Print(string(outBytes))
	return nil
}
