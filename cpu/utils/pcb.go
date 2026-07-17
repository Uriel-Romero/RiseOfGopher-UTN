package utils

type PCB struct {
	PID          int    `json:"pid"`
	PC           int    `json:"pc"`
	EstadoActual string `json:"estado"`
	TiempoUsado  string `json:"tiempo_usado"`
	IP           string `json:"ip"`
	Puerto       int    `json:"puerto"`
}

var PCBCPU *PCB
