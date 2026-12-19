package logger

import (
	"io"
	"os"
	"time"

	"github.com/rs/zerolog"
	"github.com/rs/zerolog/log"
)

type Config struct {
	Level         string `default:"error" envconfig:"LOGGER_LEVEL"`
	PrettyConsole bool   `default:"false" envconfig:"LOGGER_PRETTY_CONSOLE"`
	LoggerShowWrn bool   `default:"false" envconfig:"LOGGER_SHOW_WRN"`
	LokiURL       string `default:""      envconfig:"LOKI_URL"`
	LokiLabels    string `default:""      envconfig:"LOKI_LABELS"`
}

type FilterWriter struct {
	Out zerolog.ConsoleWriter
}

func (w FilterWriter) Write(p []byte) (int, error) {
	return w.Out.Write(p)
}

func (w FilterWriter) WriteLevel(level zerolog.Level, p []byte) (int, error) {
	if level == zerolog.WarnLevel {
		return len(p), nil
	}

	return w.Out.Write(p)
}

func Init(c Config) io.Closer {
	zerolog.TimeFieldFormat = time.RFC3339

	zerolog.SetGlobalLevel(zerolog.InfoLevel)

	level, err := zerolog.ParseLevel(c.Level)
	if err == nil && level != zerolog.NoLevel {
		zerolog.SetGlobalLevel(level)
	}

	var writers []io.Writer

	if c.PrettyConsole {
		console := zerolog.ConsoleWriter{Out: os.Stderr, TimeFormat: "15:04:05"}
		if c.LoggerShowWrn {
			writers = append(writers, console)
		} else {
			writers = append(writers, FilterWriter{Out: console})
		}
	} else {
		writers = append(writers, os.Stderr)
	}

	var lokiWriter *LokiWriter
	if c.LokiURL != "" {
		lokiWriter = NewLokiWriter(c.LokiURL, c.LokiLabels)
		writers = append(writers, lokiWriter)
	}

	log.Logger = zerolog.New(zerolog.MultiLevelWriter(writers...)).With().Timestamp().Logger()

	log.Info().Msg("logger initialized")

	if lokiWriter != nil {
		return lokiWriter
	}

	return io.NopCloser(nil)
}
