package orchestration

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"

	"github.com/EchoCog/echollama/core/echobeats"
)

// ClawcogCycle is ecco9 implementing clawcog routing.
// Own 3-phase flow runs every tick. g2/g3 switchgear crosses into the guest
// (Kobold, cog-zero, CogServer) only on steps 0, 4, 8. The guest hop reuses
// one cog-zero process, passes the ecco9 phase, and calls Kobold only for
// Relevance when UseLLM is set. A cached model-name probe may still run on a
// guest beat when UseLLM is set; that probe is not generation. Phase stays
// llm-assists-opencog. Do not start Kobold here.
type ClawcogCycle struct {
	OCRoot     string
	Python     string
	KoboldURL  string
	UseLLM     bool
	Step       int // next 12-step beat, 0..11
	HTTPClient *http.Client
	Run        func(ctx context.Context, name string, args ...string) ([]byte, error)

	mu          sync.Mutex
	worker      *cogWorker
	probeURL    string
	probeResult string
	probeUntil  time.Time
}

// ClawcogTurn is one tick of the dynamical system.
type ClawcogTurn struct {
	Input      string `json:"input"`
	Phase      string `json:"phase"`
	Skill      string `json:"skill"`
	Step       int    `json:"step"`
	Stabilizer string `json:"stabilizer"`
	HeldBy     string `json:"held_by"`
	Guest      bool   `json:"guest"`
	Intent     string `json:"intent,omitempty"`
	Atomese    string `json:"atomese,omitempty"`
	Reply      string `json:"reply"`
	LLM        bool   `json:"llm"`
	CogOK      bool   `json:"cog_ok"`
	Kobold     string `json:"kobold,omitempty"`
}

// DefaultClawcog returns the host paths used by the WSL tree.
func DefaultClawcog() *ClawcogCycle {
	return &ClawcogCycle{
		OCRoot:    "/home/d/cog/oc",
		Python:    "python3",
		KoboldURL: "http://127.0.0.1:5001",
	}
}

// Ecco9Phase maps an utterance onto echobeats' three phases.
// Affordance is a request to act, Relevance is a question, Salience is the rest.
func Ecco9Phase(input string) string {
	s := strings.TrimSpace(input)
	lower := strings.ToLower(s)
	switch {
	case strings.HasPrefix(lower, "/"),
		strings.HasPrefix(lower, "do "),
		strings.HasPrefix(lower, "run "),
		strings.HasPrefix(lower, "make "),
		strings.HasPrefix(lower, "implement "):
		return echobeats.PhaseAffordance.String()
	case strings.HasSuffix(s, "?"),
		strings.HasPrefix(lower, "what "),
		strings.HasPrefix(lower, "why "),
		strings.HasPrefix(lower, "how "),
		strings.HasPrefix(lower, "who "),
		strings.HasPrefix(lower, "where "):
		return echobeats.PhaseRelevance.String()
	default:
		return echobeats.PhaseSalience.String()
	}
}

func heldBy(s echobeats.Stabilizer) string {
	switch s {
	case echobeats.Stabilizer_OpponentProcess:
		return "g2"
	case echobeats.Stabilizer_NarrativeProcess:
		return "g3"
	case echobeats.Stabilizer_Both:
		return "g2+g3"
	default:
		return "none"
	}
}

func clawcogSkill(input string) string {
	lower := strings.ToLower(strings.TrimSpace(input))
	if strings.HasPrefix(lower, "/skill ") {
		fields := strings.Fields(lower)
		if len(fields) > 1 {
			return fields[1]
		}
	}
	return "ecco9-orchestra"
}

// Turn runs one clawcog tick. It does not start or kill servers.
func (c *ClawcogCycle) Turn(ctx context.Context, input string) (*ClawcogTurn, error) {
	if c == nil {
		c = DefaultClawcog()
	}
	input = strings.TrimSpace(input)
	if input == "" {
		return nil, fmt.Errorf("empty utterance")
	}
	step := c.Step % 12
	if step < 0 {
		step = 0
	}
	c.Step = (step + 1) % 12
	stab := echobeats.Switchgear(step)
	turn := &ClawcogTurn{
		Input:      input,
		Phase:      Ecco9Phase(input),
		Skill:      clawcogSkill(input),
		Step:       step,
		Stabilizer: stab.String(),
		HeldBy:     heldBy(stab),
	}
	// Own 3-phase flow always continues. The guest subsystem (Kobold,
	// cog-zero, CogServer) is crossed only on the synchronized reset.
	if stab != echobeats.Stabilizer_Both {
		turn.Reply = fmt.Sprintf("held by %s at step %d; own phase %s continues", turn.HeldBy, step, turn.Phase)
		return turn, nil
	}
	turn.Guest = true
	if c.UseLLM {
		turn.Kobold = c.probeKobold(ctx)
		turn.LLM = turn.Kobold != ""
	}
	raw, err := c.cogZero(ctx, input, turn.Phase)
	if err != nil {
		turn.Reply = input
		return turn, err
	}
	var parsed map[string]interface{}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		turn.Reply = strings.TrimSpace(string(raw))
		return turn, nil
	}
	if v, ok := parsed["intent"].(string); ok {
		turn.Intent = v
	}
	if v, ok := parsed["atomese"].(string); ok {
		turn.Atomese = v
	}
	if v, ok := parsed["reply"].(string); ok {
		turn.Reply = v
	}
	if v, ok := parsed["cog_ok"].(bool); ok {
		turn.CogOK = v
	}
	if turn.Reply == "" {
		turn.Reply = input
	}
	return turn, nil
}

const (
	koboldProbePositiveTTL = 30 * time.Second
	koboldProbeNegativeTTL = 2 * time.Second
	cogWorkerPingTimeout   = 8 * time.Second
)

// loopArgs is the one-shot argv after the Python binary:
// -m opencog_a0.cli --no-memory loop --phase <phase> [--llm] <utterance>
// llm is the caller's decision. This does not reclassify the utterance.
func (c *ClawcogCycle) loopArgs(input, phase string, llm bool) []string {
	args := []string{"-m", "opencog_a0.cli", "--no-memory", "loop", "--phase", phase}
	if llm {
		args = append(args, "--llm")
	}
	args = append(args, input)
	return args
}

func (c *ClawcogCycle) pythonBin() string {
	if c != nil && c.Python != "" {
		return c.Python
	}
	return "python3"
}

func (c *ClawcogCycle) cogEnv() []string {
	root := ""
	if c != nil {
		root = c.OCRoot
	}
	// Last duplicate wins in os/exec, so these override the parent environment.
	// PYTHONUNBUFFERED keeps serve's ping/turn lines from sitting in a block buffer.
	return append(os.Environ(),
		"PYTHONPATH="+root+"/cog-zero/python",
		"OPENCOG_MEM0_DISABLE=1",
		"PYTHONUNBUFFERED=1",
	)
}

func koboldGeneration(useLLM bool, phase string) bool {
	return useLLM && phase == echobeats.PhaseRelevance.String()
}

func (c *ClawcogCycle) probeKobold(ctx context.Context) string {
	if c == nil {
		return ""
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.probeURL == c.KoboldURL && time.Now().Before(c.probeUntil) {
		return c.probeResult
	}
	url := c.KoboldURL
	result := c.fetchKobold(ctx)
	if c.KoboldURL == url {
		ttl := koboldProbeNegativeTTL
		if result != "" {
			ttl = koboldProbePositiveTTL
		}
		c.probeURL = url
		c.probeResult = result
		c.probeUntil = time.Now().Add(ttl)
	}
	return result
}

func (c *ClawcogCycle) fetchKobold(ctx context.Context) string {
	client := c.HTTPClient
	if client == nil {
		client = &http.Client{Timeout: 2 * time.Second}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(c.KoboldURL, "/")+"/api/v1/model", nil)
	if err != nil {
		return ""
	}
	resp, err := client.Do(req)
	if err != nil {
		return ""
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
	if resp.StatusCode >= 400 {
		return ""
	}
	var parsed struct {
		Result string `json:"result"`
	}
	if json.Unmarshal(body, &parsed) == nil && parsed.Result != "" {
		return parsed.Result
	}
	return "up"
}

// cogZero runs the guest hop. c.Run is the one-shot test seam. Production
// (Run == nil) reuses one cog-zero serve process and falls back to one-shot
// only when that process has not yet evaluated the turn.
func (c *ClawcogCycle) cogZero(ctx context.Context, input, phase string) ([]byte, error) {
	llm := koboldGeneration(c.UseLLM, phase)
	if c.Run != nil {
		return c.oneShot(ctx, input, phase, llm)
	}
	c.mu.Lock()
	raw, err, fallback := c.evalWorkerLocked(ctx, input, phase, llm)
	c.mu.Unlock()
	if !fallback {
		return raw, err
	}
	shot, shotErr := c.oneShot(ctx, input, phase, llm)
	if shotErr != nil && err != nil {
		return nil, fmt.Errorf("%w; one-shot: %v", err, shotErr)
	}
	if shotErr != nil {
		return nil, shotErr
	}
	return shot, nil
}

// evalWorkerLocked reports fallback when the worker cannot have evaluated
// this turn, so the caller may one-shot. A successful write must not fall back:
// the serve process may already be running Atomese.
func (c *ClawcogCycle) evalWorkerLocked(ctx context.Context, input, phase string, llm bool) ([]byte, error, bool) {
	if err := ctx.Err(); err != nil {
		return nil, err, true
	}
	if c.worker != nil && c.worker.exited() {
		c.dropWorkerLocked()
	}
	if c.worker == nil {
		if err := c.ensureWorkerLocked(ctx); err != nil {
			return nil, err, true
		}
	}
	if err := writeWorkerRequest(c.worker, input, phase, llm); err != nil {
		c.dropWorkerLocked()
		return nil, err, true
	}
	unwatch := watchCancel(ctx, c.worker.stop)
	line, err := readWorkerStdout(ctx, c.worker, 0)
	unwatch()
	if err != nil {
		c.dropWorkerLocked()
		return nil, err, false
	}
	return []byte(strings.TrimSpace(line)), nil, false
}

func (c *ClawcogCycle) ensureWorkerLocked(ctx context.Context) error {
	w, err := startCogWorker(ctx, c.pythonBin(), c.OCRoot, c.cogEnv())
	if err != nil {
		return err
	}
	c.worker = w
	return nil
}

func (c *ClawcogCycle) dropWorkerLocked() {
	w := c.worker
	c.worker = nil
	if w != nil {
		w.stop()
	}
}

func (c *ClawcogCycle) oneShot(ctx context.Context, input, phase string, llm bool) ([]byte, error) {
	py := c.pythonBin()
	args := c.loopArgs(input, phase, llm)
	if c.Run != nil {
		return c.Run(ctx, py, args...)
	}
	cmd := exec.CommandContext(ctx, py, args...)
	cmd.Dir = c.OCRoot
	cmd.Env = c.cogEnv()
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg != "" {
			return nil, fmt.Errorf("cog-zero: %w: %s", err, msg)
		}
		return nil, fmt.Errorf("cog-zero: %w", err)
	}
	return stdout.Bytes(), nil
}

type cogWorker struct {
	cmd    *exec.Cmd
	cancel context.CancelFunc
	stdin  io.WriteCloser
	stdout io.ReadCloser
	reader *bufio.Reader
	done   chan struct{}
	once   sync.Once
}

func startCogWorker(ctx context.Context, py, dir string, env []string) (*cogWorker, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	wctx, cancel := context.WithCancel(context.Background())
	cmd := exec.CommandContext(wctx, py, "-m", "opencog_a0.cli", "--no-memory", "serve")
	cmd.Dir = dir
	cmd.Env = env
	cmd.WaitDelay = 2 * time.Second
	stdin, err := cmd.StdinPipe()
	if err != nil {
		cancel()
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		cancel()
		_ = stdin.Close()
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		cancel()
		_ = stdin.Close()
		_ = stdout.Close()
		return nil, err
	}
	w := &cogWorker{
		cmd:    cmd,
		cancel: cancel,
		stdin:  stdin,
		stdout: stdout,
		reader: bufio.NewReader(stdout),
		done:   make(chan struct{}),
	}
	go func() {
		_ = cmd.Wait()
		close(w.done)
	}()
	unwatch := watchCancel(ctx, w.stop)
	err = pingCogWorker(ctx, w)
	unwatch()
	if err != nil {
		w.stop()
		return nil, err
	}
	return w, nil
}

func (w *cogWorker) stop() {
	if w == nil {
		return
	}
	w.once.Do(func() {
		if w.cancel != nil {
			w.cancel()
		}
		if w.cmd != nil && w.cmd.Process != nil {
			_ = w.cmd.Process.Kill()
		}
		if w.stdin != nil {
			_ = w.stdin.Close()
		}
		if w.stdout != nil {
			_ = w.stdout.Close()
		}
	})
	if w.done != nil {
		<-w.done
	}
}

func (w *cogWorker) exited() bool {
	if w == nil || w.done == nil {
		return true
	}
	select {
	case <-w.done:
		return true
	default:
		return false
	}
}

func pingCogWorker(ctx context.Context, w *cogWorker) error {
	if err := writeFull(w.stdin, []byte("{\"op\":\"ping\"}\n")); err != nil {
		return fmt.Errorf("cog-zero worker ping: %w", err)
	}
	line, err := readWorkerStdout(ctx, w, cogWorkerPingTimeout)
	if err != nil {
		return fmt.Errorf("cog-zero worker ping: %w", err)
	}
	if !isPong(line) {
		return fmt.Errorf("cog-zero worker ping: unexpected %q", strings.TrimSpace(line))
	}
	return nil
}

func writeWorkerRequest(w *cogWorker, input, phase string, llm bool) error {
	if w == nil {
		return fmt.Errorf("cog-zero worker is not running")
	}
	payload, err := json.Marshal(struct {
		Text  string `json:"text"`
		Phase string `json:"phase"`
		LLM   bool   `json:"llm"`
	}{Text: input, Phase: phase, LLM: llm})
	if err != nil {
		return err
	}
	payload = append(payload, '\n')
	if err := writeFull(w.stdin, payload); err != nil {
		return fmt.Errorf("cog-zero worker write: %w", err)
	}
	return nil
}

func writeFull(w io.Writer, payload []byte) error {
	n, err := w.Write(payload)
	if err != nil {
		return err
	}
	if n != len(payload) {
		return io.ErrShortWrite
	}
	return nil
}

func readWorkerStdout(ctx context.Context, w *cogWorker, timeout time.Duration) (string, error) {
	type result struct {
		line string
		err  error
	}
	ch := make(chan result, 1)
	go func() {
		line, err := w.reader.ReadString('\n')
		ch <- result{line, err}
	}()
	var timeoutC <-chan time.Time
	if timeout > 0 {
		timer := time.NewTimer(timeout)
		defer timer.Stop()
		timeoutC = timer.C
	}
	select {
	case <-ctx.Done():
		return "", ctx.Err()
	case <-timeoutC:
		return "", fmt.Errorf("timeout after %s", timeout)
	case r := <-ch:
		if r.err != nil {
			return "", r.err
		}
		return r.line, nil
	}
}

func isPong(line string) bool {
	if strings.Contains(line, `"op":"pong"`) || strings.Contains(line, `"op": "pong"`) {
		return true
	}
	var msg struct {
		Op string `json:"op"`
	}
	return json.Unmarshal([]byte(strings.TrimSpace(line)), &msg) == nil && msg.Op == "pong"
}

// watchCancel kills the worker if ctx completes during startup or a read.
// The returned stop detaches the watch so a later cancel does not reap a
// worker that already finished the turn.
func watchCancel(ctx context.Context, stop func()) func() {
	if ctx == nil || ctx.Done() == nil {
		return func() {}
	}
	done := make(chan struct{})
	var once sync.Once
	go func() {
		select {
		case <-ctx.Done():
			stop()
		case <-done:
		}
	}()
	return func() {
		once.Do(func() { close(done) })
	}
}

// ClawcogPlugin exposes the cycle as an ecco9 orchestration plugin.
type ClawcogPlugin struct {
	Cycle *ClawcogCycle
}

// NewClawcogPlugin builds the plugin ecco9 registers in place of a separate gateway.
func NewClawcogPlugin(cycle *ClawcogCycle) *ClawcogPlugin {
	if cycle == nil {
		cycle = DefaultClawcog()
	}
	return &ClawcogPlugin{Cycle: cycle}
}

func (p *ClawcogPlugin) Name() string { return "clawcog" }

func (p *ClawcogPlugin) Description() string {
	return "ecco9 clawcog route: echobeats phase, optional Kobold, cog-zero, CogServer"
}

func (p *ClawcogPlugin) Execute(ctx context.Context, input string, params map[string]interface{}) (interface{}, error) {
	if p.Cycle != nil && params != nil {
		if v, ok := params["use_llm"].(bool); ok {
			p.Cycle.UseLLM = v
		}
	}
	return p.Cycle.Turn(ctx, input)
}

// EnableClawcog registers the clawcog plugin on this engine.
func (e *Engine) EnableClawcog(cycle *ClawcogCycle) {
	e.RegisterPlugin(NewClawcogPlugin(cycle))
}
