package utils

import (
	"time"

	"github.com/sisoputnfrba/tp-golang/kernel/globals"
)

type PCB struct {
	PID                int
	PC                 int
	EstadoActual       string
	TiempoUsado        float64
	EstimadoRafaga     float64 `json:"estimado_rafaga"`
	UltimaRafagaReal   int
	IP                 string
	Puerto             int
	Archivo            string
	Tamanio            int
	CancelarSuspension chan struct{} `json:"-"`

	MetricasContador map[string]int // Estado -> cantidad de veces
	MetricasTiempo   map[string]int // Estado -> tiempo acumulado en ms
	InicioEstado     time.Time
}

// Crea un proceso con los datos necesarios
func CrearPCB(pid int, estado string) *PCB {
	pcb := &PCB{
		PID:              pid,
		PC:               0,
		EstadoActual:     estado,
		EstimadoRafaga:   globals.ConfigGlobal.InitialEstimate,
		MetricasContador: make(map[string]int),
		MetricasTiempo:   make(map[string]int),
		InicioEstado:     time.Now(),
	}

	// Registrar el estado inicial en las métricas (ej: NEW)
	pcb.MetricasContador[estado] = 1
	pcb.MetricasTiempo[estado] = 0

	return pcb
}

// Crea un PCB con todos los datos necesarios para INIT_PROC
func CrearPCBConDatos(pid int, estado, archivo string, tamanio int) *PCB {
	pcb := &PCB{
		PID:                pid,
		PC:                 0,
		EstadoActual:       estado,
		Archivo:            archivo,
		Tamanio:            tamanio,
		TiempoUsado:        0,
		EstimadoRafaga:     globals.ConfigGlobal.InitialEstimate,
		IP:                 "",
		Puerto:             0,
		CancelarSuspension: make(chan struct{}),
		MetricasContador:   make(map[string]int),
		MetricasTiempo:     make(map[string]int),
		InicioEstado:       time.Now(),
	}

	// **Registrar estado inicial en métricas (NEW)**
	pcb.MetricasContador[estado] = 1
	pcb.MetricasTiempo[estado] = 0

	return pcb
}

// Proceso que se le va a enviar a memoria para que nos responda si puede iniciarlo o lo pone en la cola
type ProcesoParaMemoria struct {
	PID     int    `json:"pid"`
	Tamanio int    `json:"tamanio"`
	Archivo string `json:"archivo"`
}
