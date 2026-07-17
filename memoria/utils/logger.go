package utils

import (
	"log/slog"
	"os"
	"strings"
)

var Logger *slog.Logger

func InitLogger(logLevel string) {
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

	// Verificar que exista la carpeta logs
	if _, err := os.Stat("logs"); os.IsNotExist(err) {
		os.Mkdir("logs", 0755)
	}

	// Crear o abrir el archivo de log del módulo actual
	file, err := os.OpenFile("logs/memoria.log", os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0666)
	if err != nil {
		panic(" No se pudo crear/abrir el archivo de log: " + err.Error())
	}

	handler := slog.NewTextHandler(file, &slog.HandlerOptions{Level: lvl})
	Logger = slog.New(handler)
}
