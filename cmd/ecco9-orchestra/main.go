package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/EchoCog/echollama/orchestration"
)

func main() {
	args := os.Args[1:]
	useLLM := false
	textArgs := make([]string, 0, len(args))
	for _, a := range args {
		if a == "--llm" {
			useLLM = true
			continue
		}
		textArgs = append(textArgs, a)
	}
	text := strings.TrimSpace(strings.Join(textArgs, " "))
	if text == "" {
		fmt.Fprintln(os.Stderr, "usage: ecco9-orchestra [--llm] <utterance>")
		os.Exit(2)
	}
	cycle := orchestration.DefaultClawcog()
	cycle.UseLLM = useLLM
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	turn, err := cycle.Turn(ctx, text)
	if turn != nil {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(turn)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
