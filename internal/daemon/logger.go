package daemon

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// LogField is a key-value pair for structured logging.
type LogField struct {
	Key   string
	Value interface{}
}

func Field(key string, value interface{}) LogField { return LogField{Key: key, Value: value} }
func RepoField(repo string) LogField               { return Field("repo", repo) }
func PRField(pr int) LogField                       { return Field("pr", pr) }
func SessionField(id string) LogField               { return Field("session_id", id) }
func EventField(event string) LogField              { return Field("event", event) }
func ErrField(err error) LogField                   { return Field("error", err.Error()) }

// LogLevel controls which messages are written.
type LogLevel int

const (
	LevelDebug LogLevel = iota
	LevelInfo
	LevelWarn
	LevelError
)

// ParseLogLevel converts a string to a LogLevel. Unrecognized values default
// to LevelInfo.
func ParseLogLevel(s string) LogLevel {
	switch s {
	case "debug":
		return LevelDebug
	case "warn":
		return LevelWarn
	case "error":
		return LevelError
	default:
		return LevelInfo
	}
}

func levelFromString(s string) LogLevel {
	switch s {
	case "debug":
		return LevelDebug
	case "info":
		return LevelInfo
	case "warn":
		return LevelWarn
	case "error":
		return LevelError
	default:
		return LevelInfo
	}
}

// Logger writes structured JSONL log entries with automatic rotation.
type Logger struct {
	file     *os.File
	path     string
	mu       sync.Mutex
	maxSize  int64
	maxFiles int
	level    LogLevel
}

const (
	defaultMaxLogSize  = 50 * 1024 * 1024 // 50 MB
	defaultMaxLogFiles = 3
)

// NewLogger opens (or creates) the log file at path and returns a Logger.
func NewLogger(path string) (*Logger, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, fmt.Errorf("creating log directory: %w", err)
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return nil, fmt.Errorf("opening log file: %w", err)
	}
	return &Logger{
		file:     f,
		path:     path,
		maxSize:  defaultMaxLogSize,
		maxFiles: defaultMaxLogFiles,
		level:    LevelInfo,
	}, nil
}

// SetLevel changes the minimum log level.
func (l *Logger) SetLevel(lvl LogLevel) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.level = lvl
}

func (l *Logger) log(level, msg string, fields ...LogField) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.file == nil {
		return
	}
	if levelFromString(level) < l.level {
		return
	}
	l.maybeRotate()

	entry := map[string]interface{}{
		"ts":    time.Now().UTC().Format(time.RFC3339),
		"level": level,
		"msg":   msg,
	}
	for _, f := range fields {
		entry[f.Key] = f.Value
	}
	data, err := json.Marshal(entry)
	if err != nil {
		fmt.Fprintf(os.Stderr, "greenkeeper: log marshal error: %v\n", err)
		return
	}
	if _, err := l.file.Write(data); err != nil {
		fmt.Fprintf(os.Stderr, "greenkeeper: log write error: %v\n", err)
	}
	if _, err := l.file.Write([]byte("\n")); err != nil {
		fmt.Fprintf(os.Stderr, "greenkeeper: log write error: %v\n", err)
	}
}

func (l *Logger) Info(msg string, fields ...LogField)  { l.log("info", msg, fields...) }
func (l *Logger) Warn(msg string, fields ...LogField)  { l.log("warn", msg, fields...) }
func (l *Logger) Error(msg string, fields ...LogField) { l.log("error", msg, fields...) }
func (l *Logger) Debug(msg string, fields ...LogField) { l.log("debug", msg, fields...) }

// Close flushes and closes the underlying log file.
func (l *Logger) Close() {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.file != nil {
		_ = l.file.Close()
		l.file = nil
	}
}

// maybeRotate checks the current file size and rotates if it exceeds maxSize.
// Must be called with mu held.
func (l *Logger) maybeRotate() {
	info, err := l.file.Stat()
	if err != nil || info.Size() < l.maxSize {
		return
	}

	// Shift existing rotated files: .3→delete, .2→.3, .1→.2
	for i := l.maxFiles; i >= 1; i-- {
		src := fmt.Sprintf("%s.%d", l.path, i)
		if i == l.maxFiles {
			_ = os.Remove(src)
		} else {
			_ = os.Rename(src, fmt.Sprintf("%s.%d", l.path, i+1))
		}
	}

	_ = l.file.Close()
	_ = os.Rename(l.path, l.path+".1")

	f, err := os.OpenFile(l.path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		l.file = nil
		return
	}
	l.file = f
}
