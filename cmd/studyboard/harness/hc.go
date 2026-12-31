package harness

// hcapi.go — client for the hc core API over `hc connect` (framed JSON-RPC).

import (
	"bufio"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"sync"
	"time"
)

const (
	frameDATA   = 0
	frameCREDIT = 1
	frameCLOSE  = 2
	// credit: initial grant and batch size for CREDIT replies.
	streamInitialCredit = 256 << 10
	streamCreditBatch   = 32 << 10
	rpcTimeout          = 30 * time.Second
)

// hcError is a structured error from the core (stable kind).
type hcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    struct {
		Kind string `json:"kind"`
		Hint string `json:"hint"`
	} `json:"data"`
}

func (e *hcError) Error() string {
	if e.Data.Hint != "" {
		return fmt.Sprintf("%s (%s)", e.Message, e.Data.Hint)
	}
	return e.Message
}

type hcStream struct {
	channel  uint32
	notify   chan struct{}
	mu       sync.Mutex
	pending  [][]byte
	credit   int
	consumed int
	closed   bool
	reason   string
}

// HCClient is one hc connect connection; reconnected lazily after a drop.
type HCClient struct {
	mu      sync.Mutex
	stdmu   sync.Mutex
	cmd     *exec.Cmd
	stdin   io.WriteCloser
	out     *bufio.Reader
	nextID  int64
	waiting map[int64]chan hcReply
	streams map[uint32]*hcStream
	live    bool
}

type hcReply struct {
	ID     *int64          `json:"id"`
	Method string          `json:"method"`
	Result json.RawMessage `json:"result"`
	Error  *hcError        `json:"error"`
}

// NewHCClient opens the framed hc connect channel used by every adapter.
func NewHCClient() *HCClient {
	return &HCClient{waiting: map[int64]chan hcReply{}, streams: map[uint32]*hcStream{}}
}

// dial spawns hc connect and performs the framed handshake; idempotent.
func (c *HCClient) dial() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.live {
		return nil
	}
	if _, err := exec.LookPath("hc"); err != nil {
		return errors.New("未找到本地 Agent 服务。请查看 README 的启动说明。")
	}
	cmd := exec.Command("hc", "connect")
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	cmd.Stderr = nil
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("hc connect 启动失败：%w", err)
	}
	hello, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "hello", "params": map[string]any{"framed": true}})
	stdin.Write(append(hello, '\n'))
	out := bufio.NewReaderSize(stdout, 1<<16)
	line, err := out.ReadBytes('\n')
	if err != nil {
		cmd.Process.Kill()
		return fmt.Errorf("hc 握手失败：%w", err)
	}
	var reply hcReply
	if err := json.Unmarshal(line, &reply); err != nil || reply.Error != nil {
		cmd.Process.Kill()
		return errors.New("hc 握手被拒绝")
	}
	var helloResult struct {
		Framed bool `json:"framed"`
	}
	json.Unmarshal(reply.Result, &helloResult)
	if !helloResult.Framed {
		cmd.Process.Kill()
		return errors.New("hc 核心不支持 framed 模式")
	}
	c.cmd, c.stdin, c.out, c.live = cmd, stdin, out, true
	c.nextID = 2
	go c.readLoop()
	return nil
}

// readLoop parses frames: ch0 DATA to waiters, stream DATA to buffers.
func (c *HCClient) readLoop() {
	var header [9]byte
	for {
		if _, err := io.ReadFull(c.out, header[:]); err != nil {
			break
		}
		ch := binary.LittleEndian.Uint32(header[0:4])
		kind := header[4]
		ln := binary.LittleEndian.Uint32(header[5:9])
		payload := make([]byte, ln)
		if _, err := io.ReadFull(c.out, payload); err != nil {
			break
		}
		c.mu.Lock()
		switch {
		case ch == 0 && kind == frameDATA:
			var msg hcReply
			if json.Unmarshal(payload, &msg) == nil && msg.ID != nil {
				if wait, ok := c.waiting[*msg.ID]; ok {
					delete(c.waiting, *msg.ID)
					wait <- hcReply{Result: msg.Result, Error: msg.Error}
				}
			}
		case ch != 0:
			if s := c.streams[ch]; s != nil {
				s.mu.Lock()
				switch kind {
				case frameDATA:
					s.pending = append(s.pending, payload)
					s.credit -= len(payload)
				case frameCLOSE:
					var reason struct {
						Reason string `json:"reason"`
					}
					json.Unmarshal(payload, &reason)
					s.closed, s.reason = true, reason.Reason
				}
				s.mu.Unlock()
				select {
				case s.notify <- struct{}{}:
				default:
				}
			}
		}
		c.mu.Unlock()
	}
	// connection died: wake all waiters and streams
	c.mu.Lock()
	c.live = false
	for id, wait := range c.waiting {
		wait <- hcReply{Error: &hcError{Code: -32000, Message: "hc 连接断开"}}
		delete(c.waiting, id)
	}
	streams := make([]*hcStream, 0, len(c.streams))
	for _, s := range c.streams {
		s.mu.Lock()
		s.closed, s.reason = true, "connection lost"
		s.mu.Unlock()
		streams = append(streams, s)
	}
	c.streams = map[uint32]*hcStream{}
	c.mu.Unlock()
	for _, s := range streams {
		select {
		case s.notify <- struct{}{}:
		default:
		}
	}
}

// writeFrame serializes writes.
func (c *HCClient) writeFrame(ch uint32, kind byte, payload []byte) error {
	c.stdmu.Lock()
	defer c.stdmu.Unlock()
	var header [9]byte
	binary.LittleEndian.PutUint32(header[0:4], ch)
	header[4] = kind
	binary.LittleEndian.PutUint32(header[5:9], uint32(len(payload)))
	if _, err := c.stdin.Write(append(header[:], payload...)); err != nil {
		return err
	}
	return nil
}

// call sends one JSON-RPC request on channel 0 and awaits the reply.
func (c *HCClient) call(method string, params map[string]any) (json.RawMessage, error) {
	if err := c.dial(); err != nil {
		return nil, err
	}
	c.mu.Lock()
	c.nextID++
	id := c.nextID
	wait := make(chan hcReply, 1)
	c.waiting[id] = wait
	c.mu.Unlock()
	body, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": id, "method": method, "params": params})
	if err := c.writeFrame(0, frameDATA, body); err != nil {
		return nil, fmt.Errorf("hc 请求发送失败：%w", err)
	}
	select {
	case reply := <-wait:
		if reply.Error != nil {
			return nil, reply.Error
		}
		return reply.Result, nil
	case <-time.After(rpcTimeout):
		c.mu.Lock()
		delete(c.waiting, id)
		c.mu.Unlock()
		return nil, fmt.Errorf("hc 请求超时：%s", method)
	}
}

// Run starts an hc-hosted terminal and returns its address.
func (c *HCClient) Run(argv []string, cwd, name string) (string, error) {
	// keep: hc recovers the terminal in place after loss or daemon restart; --continue covers the rest.
	result, err := c.call("terminal.run", map[string]any{"argv": argv, "cwd": cwd, "name": name, "keep": true})
	if err != nil {
		return "", err
	}
	var run struct {
		Address string `json:"address"`
	}
	if err := json.Unmarshal(result, &run); err != nil || run.Address == "" {
		return "", errors.New("hc 未返回终端地址")
	}
	return run.Address, nil
}

type hcTerminal struct {
	Address string `json:"address"`
	Name    string `json:"name"`
	State   string `json:"state"`
	Status  *struct {
		State string `json:"state"`
	} `json:"status"`
}

// List returns terminals of this core (for reconnect recovery).
func (c *HCClient) List() ([]hcTerminal, error) {
	result, err := c.call("terminal.list", map[string]any{})
	if err != nil {
		return nil, err
	}
	var list struct {
		Terminals []hcTerminal `json:"terminals"`
	}
	if err := json.Unmarshal(result, &list); err != nil {
		return nil, err
	}
	return list.Terminals, nil
}

// Attach opens the raw duplex stream of a terminal.
func (c *HCClient) Attach(terminal string, cols, rows uint16) (*hcStream, error) {
	result, err := c.call("terminal.attach", map[string]any{"terminal": terminal, "cols": cols, "rows": rows})
	if err != nil {
		return nil, err
	}
	var attach struct {
		Channel uint32 `json:"channel"`
	}
	if err := json.Unmarshal(result, &attach); err != nil || attach.Channel == 0 {
		return nil, errors.New("hc 未返回流通道")
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	s := &hcStream{channel: attach.Channel, notify: make(chan struct{}, 1), credit: streamInitialCredit}
	c.streams[attach.Channel] = s
	return s, nil
}

// Kill terminates the terminal's program.
func (c *HCClient) Kill(terminal string) error {
	_, err := c.call("terminal.kill", map[string]any{"terminal": terminal})
	return err
}

// Templates lists the hc template registry (file-state roles).
func (c *HCClient) Templates() ([]hcTemplate, error) {
	result, err := c.call("templates.list", map[string]any{})
	if err != nil {
		return nil, err
	}
	var list struct {
		Templates []hcTemplate `json:"templates"`
	}
	if err := json.Unmarshal(result, &list); err != nil {
		return nil, err
	}
	return list.Templates, nil
}

type hcTemplate struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Command     string `json:"command"`
}

// ---- hcStream: attach-stream IO with credit accounting ----

// write sends bytes to the terminal program (pty stdin).
func (s *hcStream) write(c *HCClient, data []byte) error {
	s.mu.Lock()
	closed := s.closed
	s.mu.Unlock()
	if closed {
		return errors.New("hc 终端流已关闭")
	}
	return c.writeFrame(s.channel, frameDATA, data)
}

// read fetches pending stream output; nil on timeout. Credits consumed bytes.
func (s *hcStream) read(c *HCClient, timeout time.Duration) []byte {
	s.mu.Lock()
	for len(s.pending) == 0 && !s.closed {
		s.mu.Unlock()
		select {
		case <-s.notify:
		case <-time.After(timeout):
			return nil
		}
		s.mu.Lock()
	}
	if len(s.pending) == 0 {
		s.mu.Unlock()
		return nil
	}
	data := s.pending[0]
	s.pending = s.pending[1:]
	s.consumed += len(data)
	if s.consumed >= streamCreditBatch {
		var credit [4]byte
		binary.LittleEndian.PutUint32(credit[:], uint32(s.consumed))
		s.consumed = 0
		s.mu.Unlock()
		c.writeFrame(s.channel, frameCREDIT, credit[:])
		return data
	}
	s.mu.Unlock()
	return data
}

// closedReason reports whether the stream is closed and why.
func (s *hcStream) closedReason() (bool, string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.closed, s.reason
}
