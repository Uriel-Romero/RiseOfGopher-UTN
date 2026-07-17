package logger

import (
	"fmt"
	"log/slog"
	"os"
	"strings"
)

var Logger *slog.Logger

func InitLogger(logLevel string, idCPU string) {
	var lvl slog.Level

	switch strings.ToUpper(logLevel) {
	case "DEBUG":
		lvl = slog.LevelDebug
	case "INFO":
		lvl = slog.LevelInfo
	case "WARN":
		lvl = slog.LevelWarn
	case "ERROR":
		lvl = slog.LevelError
	default:
		lvl = slog.LevelInfo
	}

	if _, err := os.Stat("logs"); os.IsNotExist(err) {
		os.Mkdir("logs", 0755)
	}

	logFileName := fmt.Sprintf("logs/cpu_%s.log", idCPU)
	file, err := os.OpenFile(logFileName, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0666)
	if err != nil {
		panic("No se pudo crear/abrir el archivo de log: " + err.Error())
	}

	handler := slog.NewTextHandler(file, &slog.HandlerOptions{Level: lvl})
	Logger = slog.New(handler)
}

func Debugf(format string, a ...interface{}) {
	fmt.Printf("[DEBUG] "+format+"\n", a...)
}

func Infof(format string, a ...interface{}) {
	Logger.Info(fmt.Sprintf(format, a...))
}
