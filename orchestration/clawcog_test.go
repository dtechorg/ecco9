package orchestration

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/EchoCog/echollama/core/echobeats"
)

func TestEcco9Phase(t *testing.T) {
	if got := Ecco9Phase("what is the orchestra?"); got != "Relevance" {
		t.Fatalf("question phase %q", got)
	}
	if got := Ecco9Phase("run the check"); got != "Affordance" {
		t.Fatalf("act phase %q", got)
	}
	if got := Ecco9Phase("hello there"); got != "Salience" {
		t.Fatalf("chat phase %q", got)
	}
}

func TestClawcogTurnUsesCogZeroJSON(t *testing.T) {
	cycle := &ClawcogCycle{
		UseLLM: false,
		Run: func(ctx context.Context, name string, args ...string) ([]byte, error) {
			return []byte(`{"intent":"ingest","atomese":"(ConceptNode \"x\")","reply":"hello.","cog_ok":true}`), nil
		},
	}
	turn, err := cycle.Turn(context.Background(), "hello")
	if err != nil {
		t.Fatal(err)
	}
	if turn.Phase != "Salience" || turn.Skill != "ecco9-orchestra" || !turn.CogOK || turn.Reply != "hello." {
		t.Fatalf("%+v", turn)
	}
	plugin := NewClawcogPlugin(cycle)
	if plugin.Name() != "clawcog" {
		t.Fatal(plugin.Name())
	}
}

func TestSwitchgearBeat(t *testing.T) {
	both := map[int]bool{0: true, 4: true, 8: true}
	odds := map[int]bool{1: true, 3: true, 5: true, 7: true, 9: true, 11: true}
	narr := map[int]bool{2: true, 6: true, 10: true}
	for step := 0; step < 12; step++ {
		got := echobeats.Switchgear(step)
		switch {
		case both[step] && got != echobeats.Stabilizer_Both:
			t.Fatalf("step %d: %s", step, got)
		case odds[step] && got != echobeats.Stabilizer_OpponentProcess:
			t.Fatalf("step %d: %s", step, got)
		case narr[step] && got != echobeats.Stabilizer_NarrativeProcess:
			t.Fatalf("step %d: %s", step, got)
		}
	}
}

func TestGuestCrossOnlyOnBoth(t *testing.T) {
	calls := 0
	cycle := &ClawcogCycle{
		Step: 1,
		Run: func(ctx context.Context, name string, args ...string) ([]byte, error) {
			calls++
			return []byte(`{"intent":"ingest","reply":"hello.","cog_ok":true}`), nil
		},
	}
	held, err := cycle.Turn(context.Background(), "hello")
	if err != nil {
		t.Fatal(err)
	}
	if held.Guest || calls != 0 || held.Stabilizer != "OpponentProcess" || held.Phase != "Salience" {
		t.Fatalf("held %+v calls %d", held, calls)
	}
	cycle.Step = 2
	narr, err := cycle.Turn(context.Background(), "hello")
	if err != nil {
		t.Fatal(err)
	}
	if narr.Guest || narr.HeldBy != "g3" || calls != 0 {
		t.Fatalf("narrative %+v", narr)
	}
	cycle.Step = 0
	open, err := cycle.Turn(context.Background(), "hello")
	if err != nil {
		t.Fatal(err)
	}
	if !open.Guest || calls != 1 || open.Stabilizer != "Both" || !open.CogOK || open.HeldBy != "g2+g3" {
		t.Fatalf("open %+v calls %d", open, calls)
	}
}

func TestLoopArgsDoesNotReclassify(t *testing.T) {
	c := &ClawcogCycle{}
	got := c.loopArgs("hello", "Salience", false)
	want := []string{"-m", "opencog_a0.cli", "--no-memory", "loop", "--phase", "Salience", "hello"}
	if !equalArgs(got, want) {
		t.Fatalf("salience %q", got)
	}
	got = c.loopArgs("what is the orchestra?", "Relevance", true)
	want = []string{"-m", "opencog_a0.cli", "--no-memory", "loop", "--phase", "Relevance", "--llm", "what is the orchestra?"}
	if !equalArgs(got, want) {
		t.Fatalf("relevance %q", got)
	}
	// Phase is an input. "hello" stays one arg even if the caller says Relevance.
	got = c.loopArgs("hello", "Relevance", true)
	if got[len(got)-1] != "hello" || !hasArg(got, "--llm") || !hasArg(got, "Relevance") {
		t.Fatalf("reclassified %q", got)
	}
}

func TestUseLLMSalienceOmitsLLMFlag(t *testing.T) {
	args := guestHopArgs(t, true, "hello")
	assertHopArgs(t, args, "Salience", false, "hello")
}

func TestUseLLMRelevancePassesLLMFlag(t *testing.T) {
	args := guestHopArgs(t, true, "what is the orchestra?")
	assertHopArgs(t, args, "Relevance", true, "what is the orchestra?")
}

func TestUseLLMFalseRelevanceOmitsLLMFlag(t *testing.T) {
	args := guestHopArgs(t, false, "what is the orchestra?")
	assertHopArgs(t, args, "Relevance", false, "what is the orchestra?")
}

func TestUseLLMAffordanceOmitsLLMFlag(t *testing.T) {
	args := guestHopArgs(t, true, "run the check")
	assertHopArgs(t, args, "Affordance", false, "run the check")
}

func TestHeldStepDoesNotProbeOrRun(t *testing.T) {
	hits := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		_, _ = io.WriteString(w, `{"result":"should-not-probe"}`)
	}))
	t.Cleanup(srv.Close)
	calls := 0
	cycle := &ClawcogCycle{
		Step:       1,
		UseLLM:     true,
		KoboldURL:  srv.URL,
		HTTPClient: srv.Client(),
		Run: func(ctx context.Context, name string, args ...string) ([]byte, error) {
			calls++
			return []byte(`{"reply":"no","cog_ok":true}`), nil
		},
	}
	held, err := cycle.Turn(context.Background(), "hello")
	if err != nil {
		t.Fatal(err)
	}
	if held.Guest || calls != 0 || hits != 0 || held.Kobold != "" || held.Phase != "Salience" {
		t.Fatalf("held %+v calls %d hits %d", held, calls, hits)
	}
}

func TestProbeKoboldCache(t *testing.T) {
	hits := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/model" {
			http.NotFound(w, r)
			return
		}
		hits++
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"result":"test-model"}`)
	}))
	t.Cleanup(srv.Close)

	cycle := &ClawcogCycle{KoboldURL: srv.URL, HTTPClient: srv.Client()}
	ctx := context.Background()
	if got := cycle.probeKobold(ctx); got != "test-model" {
		t.Fatalf("first %q", got)
	}
	if got := cycle.probeKobold(ctx); got != "test-model" {
		t.Fatalf("cached %q", got)
	}
	if hits != 1 {
		t.Fatalf("hits %d, want 1", hits)
	}

	cycle.probeUntil = time.Now().Add(-time.Second)
	if got := cycle.probeKobold(ctx); got != "test-model" {
		t.Fatalf("expired %q", got)
	}
	if hits != 2 {
		t.Fatalf("hits after expire %d, want 2", hits)
	}

	hits2 := 0
	srv2 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits2++
		_, _ = io.WriteString(w, `{"result":"other-model"}`)
	}))
	t.Cleanup(srv2.Close)
	cycle.KoboldURL = srv2.URL
	cycle.HTTPClient = srv2.Client()
	if got := cycle.probeKobold(ctx); got != "other-model" {
		t.Fatalf("url change %q", got)
	}
	if hits2 != 1 {
		t.Fatalf("new url hits %d, want 1", hits2)
	}
	if hits != 2 {
		t.Fatalf("old url hits changed to %d", hits)
	}
}

func TestProbeKoboldNegativeCache(t *testing.T) {
	hits := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		http.Error(w, "down", http.StatusServiceUnavailable)
	}))
	t.Cleanup(srv.Close)
	cycle := &ClawcogCycle{KoboldURL: srv.URL, HTTPClient: srv.Client()}
	ctx := context.Background()
	if got := cycle.probeKobold(ctx); got != "" {
		t.Fatalf("negative %q", got)
	}
	if got := cycle.probeKobold(ctx); got != "" {
		t.Fatalf("cached negative %q", got)
	}
	if hits != 1 {
		t.Fatalf("hits %d, want 1", hits)
	}
	cycle.probeUntil = time.Now().Add(-time.Second)
	if got := cycle.probeKobold(ctx); got != "" {
		t.Fatalf("expired negative %q", got)
	}
	if hits != 2 {
		t.Fatalf("hits after expire %d, want 2", hits)
	}
}

func guestHopArgs(t *testing.T, useLLM bool, input string) []string {
	t.Helper()
	var got []string
	cycle := &ClawcogCycle{
		UseLLM: useLLM,
		Step:   0,
		Run: func(ctx context.Context, name string, args ...string) ([]byte, error) {
			if name != "python3" {
				t.Errorf("python %q", name)
			}
			got = append([]string(nil), args...)
			return []byte(`{"reply":"ok","cog_ok":true}`), nil
		},
	}
	turn, err := cycle.Turn(context.Background(), input)
	if err != nil {
		t.Fatal(err)
	}
	if !turn.Guest || turn.Phase == "" {
		t.Fatalf("turn %+v", turn)
	}
	if got == nil {
		t.Fatal("Run not called")
	}
	want := cycle.loopArgs(input, turn.Phase, koboldGeneration(useLLM, turn.Phase))
	if !equalArgs(got, want) {
		t.Fatalf("args %q want %q", got, want)
	}
	return got
}

func assertHopArgs(t *testing.T, args []string, phase string, wantLLM bool, utterance string) {
	t.Helper()
	if !hasArg(args, "--phase") || !hasArg(args, phase) || !hasArg(args, "--no-memory") {
		t.Fatalf("missing flags in %q", args)
	}
	if hasArg(args, "--llm") != wantLLM {
		t.Fatalf("--llm present=%v args %q", hasArg(args, "--llm"), args)
	}
	mem := argIndex(args, "--no-memory")
	loop := argIndex(args, "loop")
	phaseAt := argIndex(args, "--phase")
	if mem < 0 || loop < 0 || phaseAt < 0 || !(mem < loop && loop < phaseAt) || phaseAt+1 >= len(args) || args[phaseAt+1] != phase {
		t.Fatalf("flag order %q", args)
	}
	if args[len(args)-1] != utterance {
		t.Fatalf("utterance not one arg: %q", args)
	}
	if wantLLM {
		llmAt := argIndex(args, "--llm")
		if llmAt < phaseAt || llmAt > len(args)-2 {
			t.Fatalf("--llm position %q", args)
		}
	}
}

func hasArg(args []string, want string) bool {
	return argIndex(args, want) >= 0
}

func argIndex(args []string, want string) int {
	for i, a := range args {
		if a == want {
			return i
		}
	}
	return -1
}

func equalArgs(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// workerDouble is a shell stand-in for python -m opencog_a0.cli. Tests must
// not call Turn without Run, and must not spawn python3.
const workerDoubleScript = `#!/bin/sh
log="${CLAWCOG_TEST_LOG}"
mode="${CLAWCOG_TEST_MODE}"
{
  echo "start $$"
  echo "pwd:$(pwd)"
  echo "py:${PYTHONPATH}"
  echo "mem:${OPENCOG_MEM0_DISABLE}"
  echo "unbuf:${PYTHONUNBUFFERED}"
  echo "argc:$#"
} >> "$log"
i=1
for a in "$@"; do
  echo "arg${i}:${a}" >> "$log"
  i=$((i+1))
done
serve=0
for a in "$@"; do
  if [ "$a" = "serve" ]; then
    serve=1
  fi
done
if [ "$serve" != "1" ]; then
  echo "loop $$" >> "$log"
  if [ "$mode" = "fail" ]; then
    printf '%s\n' '{"stdout_only":true}'
    echo 'traceback from cog-zero' >&2
    exit 1
  fi
  echo 'stderr-noise' >&2
  printf '%s\n' '{"reply":"oneshot","cog_ok":true}'
  exit 0
fi
if [ "$mode" = "die" ]; then
  exit 1
fi
IFS= read -r line || exit 1
printf '%s\n' '{"op":"pong"}'
if [ "$mode" = "exit-after-pong" ]; then
  exit 0
fi
while IFS= read -r line; do
  echo "req:${line}" >> "$log"
  if [ "$mode" = "eof" ]; then
    exit 0
  fi
  if [ "$mode" = "hang" ]; then
    while IFS= read -r extra; do
      :
    done
    exit 0
  fi
  printf '%s\n' "$line"
done
`

func TestCogWorkerProtocol(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell worker double")
	}
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skip("sh not available")
	}
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("caller")
	}
	dir := filepath.Dir(file)
	script := filepath.Join(dir, "clawcog_worker_double.sh")
	logPath := filepath.Join(dir, "clawcog_worker_double.log")
	if err := os.WriteFile(script, []byte(workerDoubleScript), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = os.Remove(script)
		_ = os.Remove(logPath)
	})

	newCycle := func(t *testing.T, mode string) *ClawcogCycle {
		t.Helper()
		if err := os.WriteFile(logPath, nil, 0o644); err != nil {
			t.Fatal(err)
		}
		t.Setenv("CLAWCOG_TEST_LOG", logPath)
		t.Setenv("CLAWCOG_TEST_MODE", mode)
		c := &ClawcogCycle{
			OCRoot: dir,
			Python: script,
			UseLLM: true,
		}
		t.Cleanup(func() {
			c.mu.Lock()
			c.dropWorkerLocked()
			c.mu.Unlock()
		})
		return c
	}
	readLog := func(t *testing.T) string {
		t.Helper()
		b, err := os.ReadFile(logPath)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}

	t.Run("reuse", func(t *testing.T) {
		c := newCycle(t, "")
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		raw, err := c.cogZero(ctx, "hello", "Salience")
		if err != nil {
			t.Fatal(err)
		}
		var first struct {
			Text  string `json:"text"`
			Phase string `json:"phase"`
			LLM   bool   `json:"llm"`
		}
		if err := json.Unmarshal(raw, &first); err != nil {
			t.Fatalf("raw %q: %v", raw, err)
		}
		if first.Text != "hello" || first.Phase != "Salience" || first.LLM {
			t.Fatalf("request %+v", first)
		}
		raw, err = c.cogZero(ctx, "what is the orchestra?", "Relevance")
		if err != nil {
			t.Fatal(err)
		}
		var second struct {
			Text  string `json:"text"`
			Phase string `json:"phase"`
			LLM   bool   `json:"llm"`
		}
		if err := json.Unmarshal(raw, &second); err != nil {
			t.Fatalf("raw %q: %v", raw, err)
		}
		if second.Text != "what is the orchestra?" || second.Phase != "Relevance" || !second.LLM {
			t.Fatalf("request %+v", second)
		}
		log := readLog(t)
		if strings.Count(log, "\nstart ") != 1 && strings.Count(log, "start ") != 1 {
			t.Fatalf("worker restarted:\n%s", log)
		}
		if strings.Count(log, "start ") != 1 {
			t.Fatalf("starts:\n%s", log)
		}
		if strings.Contains(log, "\nloop ") || strings.Contains(log, "loop ") {
			t.Fatalf("one-shot during reuse:\n%s", log)
		}
		if !strings.Contains(log, "arg4:serve") || strings.Contains(log, "arg4:loop") {
			t.Fatalf("serve argv:\n%s", log)
		}
		if !strings.Contains(log, "py:"+dir+"/cog-zero/python") || !strings.Contains(log, "mem:1") || !strings.Contains(log, "unbuf:1") {
			t.Fatalf("env:\n%s", log)
		}
		if !strings.Contains(log, "pwd:"+dir) {
			t.Fatalf("dir:\n%s", log)
		}
		pid := workerPID(t, log)
		c.mu.Lock()
		c.dropWorkerLocked()
		c.mu.Unlock()
		if !processGone(pid) {
			t.Fatalf("worker %d leaked", pid)
		}
	})

	t.Run("ping fail falls back", func(t *testing.T) {
		c := newCycle(t, "die")
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		raw, err := c.cogZero(ctx, "hello", "Salience")
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(raw), `"reply":"oneshot"`) {
			t.Fatalf("fallback %q", raw)
		}
		log := readLog(t)
		if !strings.Contains(log, "loop ") || !strings.Contains(log, "arg3:--no-memory") || !strings.Contains(log, "arg4:loop") || !strings.Contains(log, "arg5:--phase") || !strings.Contains(log, "arg6:Salience") {
			t.Fatalf("one-shot argv:\n%s", log)
		}
		if strings.Contains(log, "arg7:--llm") {
			t.Fatalf("salience one-shot got --llm:\n%s", log)
		}
		if strings.Contains(log, "stderr-noise") {
			t.Fatalf("stderr mixed into log unexpectedly:\n%s", log)
		}
		// The successful fallback must not leave the dead serve process around.
		// one-shot is a separate short process; both must be reaped.
		for _, line := range strings.Split(log, "\n") {
			if !strings.HasPrefix(line, "start ") {
				continue
			}
			pid := workerPID(t, line)
			if !processGone(pid) {
				t.Fatalf("process %d leaked after fallback", pid)
			}
		}
	})

	t.Run("write fail falls back", func(t *testing.T) {
		c := newCycle(t, "exit-after-pong")
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		raw, err := c.cogZero(ctx, "what is the orchestra?", "Relevance")
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(raw), `"reply":"oneshot"`) {
			t.Fatalf("fallback %q", raw)
		}
		log := readLog(t)
		if !strings.Contains(log, "arg7:--llm") || !strings.Contains(log, "arg8:what is the orchestra?") {
			t.Fatalf("relevance one-shot argv:\n%s", log)
		}
	})

	t.Run("read fail does not one-shot", func(t *testing.T) {
		c := newCycle(t, "eof")
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		raw, err := c.cogZero(ctx, "hello", "Salience")
		if err == nil {
			t.Fatalf("expected read error, got %q", raw)
		}
		log := readLog(t)
		if strings.Contains(log, "loop ") {
			t.Fatalf("double-eval one-shot after successful write:\n%s", log)
		}
		if !strings.Contains(log, `req:{"text":"hello","phase":"Salience","llm":false}`) {
			t.Fatalf("request not written:\n%s", log)
		}
	})

	t.Run("cancel during read kills worker", func(t *testing.T) {
		c := newCycle(t, "hang")
		ctx, cancel := context.WithTimeout(context.Background(), 400*time.Millisecond)
		defer cancel()
		start := time.Now()
		raw, err := c.cogZero(ctx, "hello", "Salience")
		elapsed := time.Since(start)
		if err == nil {
			t.Fatalf("expected cancel, got %q", raw)
		}
		if elapsed > 3*time.Second {
			t.Fatalf("cancel took %s", elapsed)
		}
		log := readLog(t)
		if strings.Contains(log, "loop ") {
			t.Fatalf("one-shot after write on cancel:\n%s", log)
		}
		pid := workerPID(t, log)
		if !processGone(pid) {
			t.Fatalf("worker %d leaked after cancel", pid)
		}
	})

	t.Run("oneshot separates stderr", func(t *testing.T) {
		c := newCycle(t, "fail")
		raw, err := c.oneShot(context.Background(), "hello", "Salience", false)
		if err == nil || raw != nil {
			t.Fatalf("raw %q err %v", raw, err)
		}
		if !strings.Contains(err.Error(), "traceback from cog-zero") {
			t.Fatalf("stderr missing: %v", err)
		}
		if strings.Contains(err.Error(), "stdout_only") {
			t.Fatalf("stdout mixed into error: %v", err)
		}
		c2 := newCycle(t, "")
		raw, err = c2.oneShot(context.Background(), "hello", "Salience", false)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(raw), "stderr-noise") || !strings.Contains(string(raw), `"reply":"oneshot"`) {
			t.Fatalf("stdout %q", raw)
		}
	})
}

func workerPID(t *testing.T, log string) int {
	t.Helper()
	for _, line := range strings.Split(log, "\n") {
		if strings.HasPrefix(line, "start ") {
			pid, err := strconv.Atoi(strings.TrimPrefix(line, "start "))
			if err != nil {
				t.Fatal(err)
			}
			return pid
		}
	}
	t.Fatalf("no pid in %q", log)
	return 0
}

func processGone(pid int) bool {
	deadline := time.Now().Add(2 * time.Second)
	for {
		err := syscall.Kill(pid, 0)
		if err != nil {
			return true
		}
		if time.Now().After(deadline) {
			return false
		}
		time.Sleep(20 * time.Millisecond)
	}
}
