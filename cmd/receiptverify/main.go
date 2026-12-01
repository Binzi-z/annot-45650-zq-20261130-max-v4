// Command receiptverify is the read-only verifier for published security-drill
// receipts. It never writes to the input files; every result is emitted on
// stdout as JSON or a readable line.
//
// Usage:
//
//	receiptverify verify <fixture-or-case.json>
//	receiptverify oracle <small-case.json>
//	receiptverify experiment
//	receiptverify generate <cases> <eventsPerBatch>
package main

import (
	"encoding/json"
	"fmt"
	"os"

	fixture "example.com/defensive/task45650"
)

func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}
	var err error
	switch os.Args[1] {
	case "verify":
		err = runVerify(os.Args[2:])
	case "oracle":
		err = runOracle(os.Args[2:])
	case "experiment":
		err = runExperiment(os.Args[2:])
	case "generate":
		err = runGenerate(os.Args[2:])
	default:
		usage()
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "receiptverify:", err)
		os.Exit(1)
	}
}

func usage() {
	fmt.Fprintln(os.Stderr, "usage: receiptverify {verify <file.json> | oracle <file.json> | experiment | generate <batches> <eventsPerBatch>}")
}

func readCases(path string) ([]fixture.Case, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return fixture.LoadCases(data)
}

func emit(v any) {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return
	}
	fmt.Println(string(data))
}

func runVerify(args []string) error {
	if len(args) != 1 {
		return fmt.Errorf("verify needs exactly one input file")
	}
	cases, err := readCases(args[0])
	if err != nil {
		return err
	}
	allLegal := true
	for _, c := range cases {
		v := fixture.Verify(c)
		emit(v)
		if !v.Legal {
			allLegal = false
		}
	}
	if !allLegal {
		// A non-zero exit makes the tool scriptable in a drill pipeline.
		os.Exit(3)
	}
	return nil
}

func runOracle(args []string) error {
	if len(args) != 1 {
		return fmt.Errorf("oracle needs exactly one small input file")
	}
	cases, err := readCases(args[0])
	if err != nil {
		return err
	}
	for _, c := range cases {
		rep, err := fixture.ExhaustiveOracle(c, 10, 200000)
		if err != nil {
			return fmt.Errorf("case %q: %w", c.ID, err)
		}
		emit(rep)
	}
	return nil
}

func runExperiment(args []string) error {
	if len(args) != 0 {
		return fmt.Errorf("experiment takes no arguments")
	}
	lf := fixture.GenerateLargeFixture(fixture.LargeFixtureConfig{
		Batches:           24,
		EventsPerBatch:    5,
		AnchorEvery:       6,
		EmptyBatchIndices: map[int]bool{7: true, 19: true},
		Seed:              3,
	})
	emit(fixture.RunRetentionExperiment(lf))
	return nil
}

func runGenerate(args []string) error {
	if len(args) != 2 {
		return fmt.Errorf("generate needs <batches> <eventsPerBatch>")
	}
	var batches, perBatch int
	if _, err := fmt.Sscanf(args[0], "%d", &batches); err != nil {
		return err
	}
	if _, err := fmt.Sscanf(args[1], "%d", &perBatch); err != nil {
		return err
	}
	lf := fixture.GenerateLargeFixture(fixture.LargeFixtureConfig{
		Batches:           batches,
		EventsPerBatch:    perBatch,
		AnchorEvery:       6,
		EmptyBatchIndices: map[int]bool{batches / 3: true},
	})
	emit(lf)
	return nil
}
