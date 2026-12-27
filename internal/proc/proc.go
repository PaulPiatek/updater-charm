package proc

import (
	"bufio"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"strings"
	"sync"

	"updater-charm/internal/console"
	"updater-charm/internal/log"
)

type Result struct {
	Code   int
	Stdout string
	Stderr string
}

type LineFunc func(stream string, line string)

type Options struct {
	Cwd    string
	Env    []string
	Src    string
	Item   string
	OnLine LineFunc
}

func Run(ctx context.Context, cmd []string, options Options) (Result, error) {
	if len(cmd) == 0 {
		return Result{}, errors.New("empty command")
	}
	return console.WithRestored(func() (Result, error) {
		return run(ctx, cmd, options)
	})
}

func run(ctx context.Context, command []string, options Options) (Result, error) {
	program := command[0]
	style := log.StyleCapture
	var cmd *exec.Cmd
	if isShim(program) {
		style = log.StyleShim
		comspec := os.Getenv("ComSpec")
		if comspec == "" {
			comspec = "cmd.exe"
		}
		cmd = exec.CommandContext(ctx, comspec)
		setSysProcAttr(cmd, true, `/d /s /c "`+joinCmdArgs(command)+`"`)
	} else {
		cmd = exec.CommandContext(ctx, program, command[1:]...)
		setSysProcAttr(cmd, true, "")
	}
	cmd.Dir = options.Cwd
	if len(options.Env) > 0 {
		cmd.Env = append(os.Environ(), options.Env...)
	}

	procLog := log.BeginProcLog(command, style, log.ProcLogOptions{
		Cwd:  options.Cwd,
		Src:  options.Src,
		Item: options.Item,
	})

	stdoutPipe, err := cmd.StdoutPipe()
	if err != nil {
		procLog.Failed(err)
		return Result{}, err
	}
	stderrPipe, err := cmd.StderrPipe()
	if err != nil {
		procLog.Failed(err)
		return Result{}, err
	}

	if err := cmd.Start(); err != nil {
		procLog.Failed(err)
		return Result{}, err
	}
	procLog.Spawned(cmd.Process.Pid)

	var (
		lineMu         sync.Mutex
		stdout, stderr string
	)
	var wg sync.WaitGroup
	emit := func(stream, line string) {
		if options.OnLine == nil {
			return
		}
		lineMu.Lock()
		defer lineMu.Unlock()
		options.OnLine(stream, line)
	}
	wg.Add(2)
	go func() {
		defer wg.Done()
		stdout, _ = pump(stdoutPipe, "out", emit, procLog)
	}()
	go func() {
		defer wg.Done()
		stderr, _ = pump(stderrPipe, "err", emit, procLog)
	}()
	wg.Wait()

	waitErr := cmd.Wait()
	code := 0
	if waitErr != nil {
		var exitErr *exec.ExitError
		if errors.As(waitErr, &exitErr) {
			code = exitErr.ExitCode()
			if code == 0 {
				code = -1
			}
		} else {
			procLog.Failed(waitErr)
			return Result{Code: -1, Stdout: stdout, Stderr: stderr}, waitErr
		}
	}
	signal := ""
	if ctx.Err() != nil {
		signal = "killed"
	}
	procLog.Exited(code, signal, stdout, stderr)
	return Result{Code: code, Stdout: stdout, Stderr: stderr}, nil
}

func pump(r io.Reader, which string, emit func(stream, line string), procLog *log.ProcLog) (string, error) {
	var out strings.Builder
	var lineBuf strings.Builder
	reader := bufio.NewReader(r)
	for {
		chunk, err := reader.ReadString('\n')
		if len(chunk) > 0 {
			procLog.Push(which, []byte(chunk))
			out.WriteString(chunk)
			lineBuf.WriteString(chunk)
			for {
				text := lineBuf.String()
				index := strings.IndexByte(text, '\n')
				if index == -1 {
					break
				}
				line := strings.TrimSuffix(text[:index], "\r")
				lineBuf.Reset()
				lineBuf.WriteString(text[index+1:])
				emit(which, line)
			}
		}
		if err != nil {
			if lineBuf.Len() > 0 {
				emit(which, strings.TrimSuffix(lineBuf.String(), "\r"))
			}
			if errors.Is(err, io.EOF) {
				return out.String(), nil
			}
			return out.String(), err
		}
	}
}

func joinCmdArgs(command []string) string {
	quoted := make([]string, len(command))
	for i, arg := range command {
		quoted[i] = quoteCmdArg(arg)
	}
	return strings.Join(quoted, " ")
}

func quoteCmdArg(arg string) string {
	if arg == "" {
		return `""`
	}
	if !strings.ContainsAny(arg, " \t&|<>()^\"") {
		return arg
	}
	return `"` + strings.ReplaceAll(arg, `"`, `\"`) + `"`
}

func Which(command string, fallback string) string {
	if resolved, err := exec.LookPath(command); err == nil {
		return resolved
	}
	return fallback
}
