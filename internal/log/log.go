package log

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	charmlog "charm.land/log/v2"
	"github.com/charmbracelet/x/term"
)

type Level string

const (
	Debug Level = "debug"
	Info  Level = "info"
	Warn  Level = "warn"
	Error Level = "error"
	Off   Level = "off"
)

type Mode string

const (
	ModeTUI      Mode = "tui"
	ModeHeadless Mode = "headless"
	ModeJSON     Mode = "json"
	ModeDryRun   Mode = "dry-run"
	ModeUnknown  Mode = "unknown"
)

type Fields map[string]any

type ProcStyle string

const (
	StyleInherit ProcStyle = "inherit"
	StyleShim    ProcStyle = "shim"
	StyleCapture ProcStyle = "capture"
)

const (
	MaxFieldChars     = 8 * 1024
	MaxLineChars      = 32 * 1024
	keepFiles         = 10
	maxDirBytes       = 2 * 1024 * 1024
	defaultHeartbeats = 5 * time.Second
	defaultStall      = 180 * time.Second
	tailBuffer        = 2 * 1024
)

type logState struct {
	file    string
	handle  *os.File
	logger  *charmlog.Logger
	floor   int
	mode    Mode
	session string
	seq     int
}

var (
	mu            sync.Mutex
	state         *logState
	off           bool
	levelOverride *Level
	fileOverride  *string
	mode          = ModeUnknown
	procSeq       int
	startedAt     = time.Now()
	reservedKeys  = map[string]bool{
		"ts": true, "mono": true, "seq": true, "level": true,
		"event": true, "session": true, "pid": true, "mode": true,
	}
)

func init() {
	charmlog.TimestampKey = "ts"
	charmlog.MessageKey = "event"
}

func levelRank(level Level) int {
	switch level {
	case Debug:
		return 10
	case Info:
		return 20
	case Warn:
		return 30
	case Error:
		return 40
	default:
		return 0
	}
}

func charmLevel(level Level) charmlog.Level {
	switch level {
	case Debug:
		return charmlog.DebugLevel
	case Warn:
		return charmlog.WarnLevel
	case Error:
		return charmlog.ErrorLevel
	default:
		return charmlog.InfoLevel
	}
}

func envLevel() Level {
	raw := strings.ToLower(strings.TrimSpace(os.Getenv("UPDATER_LOG_LEVEL")))
	switch raw {
	case "off", "none", "silent":
		return Off
	case "debug":
		return Debug
	case "info":
		return Info
	case "warn":
		return Warn
	case "error":
		return Error
	}
	if testing.Testing() {
		return Off
	}
	return Info
}

func envDuration(name string, fallback time.Duration) time.Duration {
	raw := strings.TrimSpace(os.Getenv(name))
	if raw == "" {
		return fallback
	}
	var value float64
	if _, err := fmt.Sscanf(raw, "%f", &value); err != nil || value <= 0 || math.IsNaN(value) || math.IsInf(value, 0) {
		return fallback
	}
	return time.Duration(math.Round(value)) * time.Millisecond
}

func stamp(date time.Time) string {
	return date.Format("20060102-150405")
}

func randomSession() string {
	buf := make([]byte, 4)
	if _, err := rand.Read(buf); err != nil {
		return "00000000"
	}
	return hex.EncodeToString(buf)
}

func prune(dir string) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	type candidate struct {
		path  string
		mtime time.Time
		size  int64
	}
	found := make([]candidate, 0, len(entries))
	for _, entry := range entries {
		name := entry.Name()
		if !strings.HasPrefix(name, "updater-") || !strings.HasSuffix(name, ".log") {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			continue
		}
		found = append(found, candidate{path: filepath.Join(dir, name), mtime: info.ModTime(), size: info.Size()})
	}
	sort.Slice(found, func(i, j int) bool { return found[i].mtime.After(found[j].mtime) })
	var bytesTotal int64
	for index, entry := range found {
		bytesTotal += entry.size
		if index >= keepFiles-1 || bytesTotal > maxDirBytes {
			_ = os.Remove(entry.path)
		}
	}
}

func ensureLocked() *logState {
	if off {
		return nil
	}
	if state != nil {
		return state
	}
	level := envLevel()
	if levelOverride != nil {
		level = *levelOverride
	}
	if level == Off {
		off = true
		return nil
	}
	file := ""
	if fileOverride != nil {
		file = *fileOverride
	} else {
		base := strings.TrimSpace(os.Getenv("UPDATER_LOG_DIR"))
		if base == "" {
			base = filepath.Join(os.TempDir(), "updater-tui")
		}
		file = filepath.Join(base, fmt.Sprintf("updater-%s-%d.log", stamp(time.Now()), os.Getpid()))
	}
	dir := filepath.Dir(file)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		off = true
		return nil
	}
	if fileOverride == nil {
		prune(dir)
	}
	handle, err := os.OpenFile(file, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		off = true
		return nil
	}
	logger := charmlog.NewWithOptions(handle, charmlog.Options{
		Level:           charmLevel(level),
		Formatter:       charmlog.JSONFormatter,
		ReportTimestamp: true,
		TimeFunction:    charmlog.NowUTC,
		TimeFormat:      "2006-01-02T15:04:05.000Z07:00",
	})
	state = &logState{
		file:    file,
		handle:  handle,
		logger:  logger,
		floor:   levelRank(level),
		mode:    mode,
		session: randomSession(),
	}
	return state
}

func Reset() {
	mu.Lock()
	defer mu.Unlock()
	if state != nil && state.handle != nil {
		_ = state.handle.Close()
	}
	state = nil
	off = false
	levelOverride = nil
	fileOverride = nil
	mode = ModeUnknown
}

func SetMode(next Mode) {
	mu.Lock()
	defer mu.Unlock()
	mode = next
	if state != nil {
		state.mode = next
	}
}

func SetLevel(level Level) {
	mu.Lock()
	defer mu.Unlock()
	value := level
	levelOverride = &value
	if state != nil && state.handle != nil {
		_ = state.handle.Close()
	}
	state = nil
	off = false
}

func SetFile(file string) {
	mu.Lock()
	defer mu.Unlock()
	value := file
	fileOverride = &value
	if state != nil && state.handle != nil {
		_ = state.handle.Close()
	}
	state = nil
	off = false
}

func Path() string {
	mu.Lock()
	defer mu.Unlock()
	current := ensureLocked()
	if current == nil {
		return ""
	}
	return current.file
}

func Enabled() bool {
	mu.Lock()
	defer mu.Unlock()
	return ensureLocked() != nil
}

func Start(extra Fields) string {
	mu.Lock()
	defer mu.Unlock()
	current := ensureLocked()
	if current == nil {
		return ""
	}
	columns, rows := 0, 0
	if w, h, err := term.GetSize(os.Stdout.Fd()); err == nil {
		columns, rows = w, h
	}
	fields := Fields{
		"file":     current.file,
		"mode":     current.mode,
		"platform": runtime.GOOS + " " + runtime.GOARCH,
		"go":       runtime.Version(),
		"argv":     os.Args,
		"tty": Fields{
			"stdin":  term.IsTerminal(os.Stdin.Fd()),
			"stdout": term.IsTerminal(os.Stdout.Fd()),
		},
		"terminal": Fields{
			"columns": columns,
			"rows":    rows,
		},
	}
	for key, value := range extra {
		fields[key] = value
	}
	writeLocked(current, "session.start", fields, Info)
	return current.file
}

func End(exitCode int, extra Fields) {
	fields := Fields{"exitCode": exitCode, "file": Path()}
	for key, value := range extra {
		fields[key] = value
	}
	level := Info
	if exitCode != 0 {
		level = Warn
	}
	Log("session.end", fields, level)
}

func Clip(text string, maxChars int) string {
	runes := []rune(text)
	if len(runes) <= maxChars {
		return text
	}
	return string(runes[:maxChars]) + fmt.Sprintf("…<%d more chars>", len(runes)-maxChars)
}

func TailOf(text string, maxChars int) string {
	runes := []rune(text)
	if len(runes) <= maxChars {
		return text
	}
	return fmt.Sprintf("…<%d earlier chars>", len(runes)-maxChars) + string(runes[len(runes)-maxChars:])
}

func keepTail(text string, maxChars int) string {
	runes := []rune(text)
	if len(runes) <= maxChars {
		return text
	}
	return string(runes[len(runes)-maxChars:])
}

func sanitize(value any, depth int) any {
	if value == nil {
		return nil
	}
	switch v := value.(type) {
	case string:
		return Clip(v, MaxFieldChars)
	case []byte:
		return Clip(string(v), MaxFieldChars)
	case bool:
		return v
	case error:
		return Fields{
			"name":    fmt.Sprintf("%T", v),
			"message": Clip(v.Error(), MaxFieldChars),
		}
	case Fields:
		if depth >= 4 {
			return "[…]"
		}
		out := make(Fields, len(v))
		for key, item := range v {
			out[key] = sanitize(item, depth+1)
		}
		return out
	case time.Time:
		return v.UTC().Format(time.RFC3339Nano)
	}

	rv := reflect.ValueOf(value)
	switch rv.Kind() {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return rv.Int()
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
		return rv.Uint()
	case reflect.Float32, reflect.Float64:
		f := rv.Float()
		if math.IsNaN(f) || math.IsInf(f, 0) {
			return fmt.Sprint(f)
		}
		return f
	case reflect.Bool:
		return rv.Bool()
	case reflect.String:
		return Clip(rv.String(), MaxFieldChars)
	case reflect.Ptr, reflect.Interface:
		if rv.IsNil() {
			return nil
		}
		return sanitize(rv.Elem().Interface(), depth+1)
	case reflect.Slice, reflect.Array:
		if depth >= 8 {
			return "[…]"
		}
		length := rv.Len()
		head := min(length, 20)
		out := make([]any, 0, head+1)
		for i := 0; i < head; i++ {
			out = append(out, sanitize(rv.Index(i).Interface(), depth+1))
		}
		if length > head {
			out = append(out, fmt.Sprintf("…<%d more items>", length-head))
		}
		return out
	case reflect.Map:
		if depth >= 4 {
			return "[…]"
		}
		keys := rv.MapKeys()
		names := make([]string, 0, len(keys))
		byName := make(map[string]any, len(keys))
		for _, key := range keys {
			name := fmt.Sprint(key.Interface())
			names = append(names, name)
			byName[name] = rv.MapIndex(key).Interface()
		}
		sort.Strings(names)
		out := make(Fields, len(names))
		for _, name := range names {
			out[name] = sanitize(byName[name], depth+1)
		}
		return out
	default:
		return Clip(fmt.Sprint(value), MaxFieldChars)
	}
}

func Log(event string, data Fields, level Level) {
	defer func() {
		_ = recover()
	}()
	mu.Lock()
	defer mu.Unlock()
	current := ensureLocked()
	if current == nil {
		return
	}
	writeLocked(current, event, data, level)
}

func writeLocked(current *logState, event string, data Fields, level Level) {
	if levelRank(level) < current.floor {
		return
	}
	seq := current.seq + 1
	current.seq = seq
	mono := time.Since(startedAt).Milliseconds()

	clean := make(Fields, len(data))
	if data != nil {
		raw := sanitize(data, 0)
		if fields, ok := raw.(Fields); ok {
			for key, value := range fields {
				if reservedKeys[key] {
					continue
				}
				clean[key] = value
			}
		}
	}

	envelope := Fields{
		"ts":      time.Now().UTC().Format("2006-01-02T15:04:05.000Z07:00"),
		"mono":    mono,
		"seq":     seq,
		"level":   string(level),
		"event":   event,
		"session": current.session,
		"pid":     os.Getpid(),
		"mode":    string(current.mode),
	}
	probe := make(Fields, len(envelope)+len(clean))
	for key, value := range envelope {
		probe[key] = value
	}
	for key, value := range clean {
		probe[key] = value
	}
	raw, err := json.Marshal(probe)
	if err != nil {
		raw = []byte("{}")
	}
	if len(raw) > MaxLineChars {
		clean = Fields{
			"data": Fields{
				"dropped": "event too large",
				"chars":   len(raw),
				"head":    Clip(string(raw), 2048),
			},
		}
	}

	keys := make([]string, 0, len(clean))
	for key := range clean {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	keyvals := make([]any, 0, 10+len(keys)*2)
	keyvals = append(keyvals,
		"mono", mono,
		"seq", seq,
		"session", current.session,
		"pid", os.Getpid(),
		"mode", string(current.mode),
	)
	for _, key := range keys {
		keyvals = append(keyvals, key, clean[key])
	}
	current.logger.Log(charmLevel(level), event, keyvals...)
}

// ---------------------------------------------------------------------------
// Child process instrumentation
// ---------------------------------------------------------------------------

type ProcLogOptions struct {
	Cwd  string
	Src  string
	Item string
}

type ProcLog struct {
	id        int
	style     ProcStyle
	options   ProcLogOptions
	cmd       []string
	startedAt time.Time

	mu       sync.Mutex
	childPID *int
	tails    struct{ out, err string }
	bytesOut int
	bytesErr int
	stop     chan struct{}
	stopOnce sync.Once
	active   bool
}

func BeginProcLog(cmd []string, style ProcStyle, options ProcLogOptions) *ProcLog {
	if !Enabled() {
		return nil
	}
	mu.Lock()
	procSeq++
	id := procSeq
	mu.Unlock()
	return &ProcLog{
		id:        id,
		style:     style,
		options:   options,
		cmd:       append([]string(nil), cmd...),
		startedAt: time.Now(),
		stop:      make(chan struct{}),
	}
}

func (p *ProcLog) base() Fields {
	if p == nil {
		return Fields{}
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	var childPID any
	if p.childPID != nil {
		childPID = *p.childPID
	}
	fields := Fields{
		"spawn":     p.id,
		"childPid":  childPID,
		"elapsedMs": time.Since(p.startedAt).Milliseconds(),
		"bytesOut":  p.bytesOut,
		"bytesErr":  p.bytesErr,
	}
	if p.options.Src != "" {
		fields["src"] = p.options.Src
	}
	if p.options.Item != "" {
		fields["item"] = p.options.Item
	}
	return fields
}

func (p *ProcLog) spawnFields() Fields {
	if p == nil {
		return Fields{}
	}
	fields := p.base()
	fields["style"] = string(p.style)
	cwd := any(nil)
	if p.options.Cwd != "" {
		cwd = p.options.Cwd
	}
	fields["cwd"] = cwd
	fields["argv"] = p.cmd
	fields["command"] = Clip(strings.Join(p.cmd, " "), 2048)
	return fields
}

func (p *ProcLog) Spawned(pid int) {
	if p == nil {
		return
	}
	p.mu.Lock()
	if pid > 0 {
		value := pid
		p.childPID = &value
	}
	p.mu.Unlock()
	Log("proc.spawn", p.spawnFields(), Info)
	if !Enabled() {
		return
	}
	p.mu.Lock()
	if p.active {
		p.mu.Unlock()
		return
	}
	p.active = true
	p.mu.Unlock()

	heartbeat := envDuration("UPDATER_LOG_HEARTBEAT_MS", defaultHeartbeats)
	stall := envDuration("UPDATER_LOG_STALL_MS", defaultStall)
	go p.watch(heartbeat, "proc.heartbeat", Info, func(fields Fields) {
		fields["tail"] = TailOf(p.tailText(), 160)
	})
	go p.watch(stall, "proc.stall", Warn, func(fields Fields) {
		fields["tail"] = TailOf(p.tailText(), 400)
		fields["note"] = "child has not exited; it is not being killed"
	})
}

func (p *ProcLog) watch(every time.Duration, event string, level Level, decorate func(Fields)) {
	ticker := time.NewTicker(every)
	defer ticker.Stop()
	for {
		select {
		case <-p.stop:
			return
		case <-ticker.C:
			fields := p.base()
			decorate(fields)
			Log(event, fields, level)
		}
	}
}

func (p *ProcLog) tailText() string {
	if p == nil {
		return ""
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.tails.out != "" {
		return p.tails.out
	}
	return p.tails.err
}

func (p *ProcLog) stopTimers() {
	if p == nil {
		return
	}
	p.stopOnce.Do(func() {
		close(p.stop)
	})
}

func (p *ProcLog) Failed(err error) {
	if p == nil {
		return
	}
	p.stopTimers()
	fields := p.spawnFields()
	fields["error"] = err
	Log("proc.spawn.error", fields, Error)
}

func (p *ProcLog) Push(which string, bytes []byte) {
	if p == nil {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	text := string(bytes)
	if which == "out" {
		p.bytesOut += len(bytes)
		p.tails.out = keepTail(p.tails.out+text, tailBuffer)
	} else {
		p.bytesErr += len(bytes)
		p.tails.err = keepTail(p.tails.err+text, tailBuffer)
	}
}

func (p *ProcLog) Exited(code int, signal string, stdout, stderr string) {
	if p == nil {
		return
	}
	p.stopTimers()
	ok := code == 0 && signal == ""
	signalValue := any(nil)
	if signal != "" {
		signalValue = signal
	}
	exitFields := p.base()
	exitFields["code"] = code
	exitFields["signal"] = signalValue
	level := Info
	if !ok {
		level = Warn
	}
	Log("proc.exit", exitFields, level)

	out := stdout
	if out == "" {
		p.mu.Lock()
		out = p.tails.out
		p.mu.Unlock()
	}
	errText := stderr
	if errText == "" {
		p.mu.Lock()
		errText = p.tails.err
		p.mu.Unlock()
	}
	maxChars := 400
	if !ok {
		maxChars = 4096
	}
	tail := Fields{
		"spawn":       p.id,
		"stdoutTail":  TailOf(out, maxChars),
		"stderrTail":  TailOf(errText, maxChars),
		"stdoutChars": len([]rune(stdout)),
		"stderrChars": len([]rune(stderr)),
	}
	if p.options.Src != "" {
		tail["src"] = p.options.Src
	}
	if p.options.Item != "" {
		tail["item"] = p.options.Item
	}
	Log("proc.tail", tail, level)
}

func (p *ProcLog) Dispose() {
	if p == nil {
		return
	}
	p.stopTimers()
}
