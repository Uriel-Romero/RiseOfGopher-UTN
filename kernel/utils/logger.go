package utils

import (
	"log/slog"
	"os"
	"strings"
	"fmt"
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

	// Verificamos carpeta logs
	if _, err := os.Stat("logs"); os.IsNotExist(err) {
		os.Mkdir("logs", 0755)
	}

	file, err := os.OpenFile("logs/kernel.log", os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0666)
	if err != nil {
		panic("No se pudo crear/abrir el archivo de log: " + err.Error())
	}

	handler := slog.NewTextHandler(file, &slog.HandlerOptions{Level: lvl})
	Logger = slog.New(handler)
}

// Logs obligatorios en formato consigna

func LogSyscall(pid int, syscall string) {
	Logger.Info(fmt.Sprintf("## (%d) - Solicitó syscall: %s", pid, syscall))
}

func LogCreacionProceso(pid int) {
	Logger.Info(fmt.Sprintf("## (%d) Se crea el proceso - Estado: NEW", pid))
}

func LogBloqueoIO(pid int, dispositivo string) {
	Logger.Info(fmt.Sprintf("## (%d) - Bloqueado por IO: %s", pid, dispositivo))
}

func LogFinIO(pid int) {
	Logger.Info(fmt.Sprintf("## (%d) finalizó IO y pasa a READY", pid))
}

func LogDesalojoSJF(pid int) {
	Logger.Info(fmt.Sprintf("## (%d) - Desalojado por fin de SJF", pid))
}

func LogFinProceso(pid int) {
	Logger.Info(fmt.Sprintf("## (%d) - Finaliza el proceso", pid))
}

func LogMetricasEstado(pid int, metricas map[string]struct{ Count, Time int }) {
	msg := fmt.Sprintf("## (%d) - Métricas de estado:", pid)
	for estado, data := range metricas {
		msg += fmt.Sprintf(" %s (%d) (%d),", estado, data.Count, data.Time)
	}
	if len(msg) > 0 {
		msg = msg[:len(msg)-1]
	}
	Logger.Info(msg)
}
func LogCambioEstado(pid int, anterior, actual string) {
	Logger.Info(fmt.Sprintf("## (%d) Pasa del estado %s al estado %s", pid, anterior, actual))
}