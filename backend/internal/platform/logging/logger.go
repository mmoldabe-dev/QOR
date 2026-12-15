package logging

import (
	"errors"
	"io"
	"log/slog"
	"strings"
)

func New(output io.Writer, format, levelName, environment string) (*slog.Logger, error) {
	var level slog.Level
	if levelName = strings.TrimSpace(levelName); levelName != "" {
		if err := level.UnmarshalText([]byte(levelName)); err != nil {
			return nil, errors.New("LOG_LEVEL is invalid")
		}
	}

	environment = strings.TrimSpace(environment)
	if environment == "" {
		environment = "local"
	}

	options := &slog.HandlerOptions{Level: level}
	var handler slog.Handler

	switch strings.ToLower(strings.TrimSpace(format)) {
	case "", "json":
		handler = slog.NewJSONHandler(output, options)
	case "text":
		options.ReplaceAttr = func(groups []string, attr slog.Attr) slog.Attr {
			if len(groups) == 0 && attr.Key == slog.TimeKey {
				attr.Value = slog.StringValue(attr.Value.Time().UTC().Format(
					"2006-01-02T15:04:05.000Z",
				))
			}
			return attr
		}
		handler = slog.NewTextHandler(output, options)
	default:
		return nil, errors.New("LOG_FORMAT must be text or json")
	}

	return slog.New(handler).With("service", "qor-api", "env", environment), nil
}
