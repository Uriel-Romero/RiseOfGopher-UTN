package main

import (
	"bufio"
	"fmt"
	"log"
	"net/http"
	"os"
	"strings"

	"github.com/sisoputnfrba/tp-golang/kernel/globals"
	"github.com/sisoputnfrba/tp-golang/kernel/utils"
)

func main() {
	//  DEFAULT config general (sin argumento)
	rutaConfig := "kernel/config.json"

	//  Chequeo argumento --algoritmo
	if len(os.Args) > 1 {
		for _, arg := range os.Args[1:] {
			if strings.HasPrefix(arg, "--algoritmo=") {
				val := strings.TrimPrefix(arg, "--algoritmo=")
				val = strings.TrimSpace(strings.ToUpper(val))
				fmt.Println("este es el val ", val)
				rutaConfig = fmt.Sprintf("kernel/configs/config%s.json", val)
				fmt.Printf(" Usando archivo de configuración específico: %s\n", rutaConfig)
			}
		}
	} else {
		fmt.Println(" No se pasó --algoritmo. Usando kernel/config.json por defecto.")
	}

	//  Cargar la config elegida
	config := utils.CargarConfig(rutaConfig)
	globals.ConfigGlobal = config

	//  Mostrar datos clave de la config cargada
	log.Printf(" Configuración cargada:")
	log.Printf("  - Algoritmo elegido: %s", globals.ConfigGlobal.SchedulerAlgorithm)
	log.Printf("  - IP Memoria: %s", globals.ConfigGlobal.IPMemoria)
	log.Printf("  - Puerto Memoria: %d", globals.ConfigGlobal.PuertoMemoria)

	//  Inicializar logger
	utils.InitLogger(globals.ConfigGlobal.LogLevel)
	utils.Logger.Info("Kernel iniciado correctamente")

	//  Hacer Handshake con Memoria
	utils.HacerHandshake("Memoria", globals.ConfigGlobal.IPMemoria, globals.ConfigGlobal.PuertoMemoria)

	//  Inicializar canales
	utils.CPUsDisponibles = make(chan struct{}, 100)
	utils.CPUsDisponibles <- struct{}{}

	//  Registrar endpoints
	http.HandleFunc("/handshake", utils.ManejarHandshake)
	http.HandleFunc("/iniciar_proceso", utils.IniciarProcesoHandler)
	http.HandleFunc("/io_finalizado", utils.IoFinalizadoHandler)
	http.HandleFunc("/io_muere", utils.MuerteIO)
	http.HandleFunc("/cpu_finalizo", utils.ProcesoDesdeCPUHandler)
	http.HandleFunc("/creando_con_init_proc", utils.ManejarInitProc)
	http.HandleFunc("/interrumpir", utils.ManejarInterrupcion)
	//http.HandleFunc("/syscall/DUMP_MEMORY", utils.HandlerSyscallDump)

	//  Levantar servidor HTTP
	go func() {
		utils.Logger.Info(fmt.Sprintf("Kernel escuchando en puerto %d", globals.ConfigGlobal.PuertoKernel))
		err := http.ListenAndServe(fmt.Sprintf(":%d", globals.ConfigGlobal.PuertoKernel), nil)
		if err != nil {
			utils.Logger.Error(" No se pudo iniciar el servidor HTTP", "error", err)
			log.Fatal("No se pudo iniciar el servidor HTTP:", err)
		}
	}()

	//  Crear Proceso Inicial
	utils.Logger.Info("Memoria conectada.")

	fmt.Println("Presioná ENTER para iniciar el Planificador de Largo Plazo...")
	bufio.NewReader(os.Stdin).ReadString('\n')

	utils.Logger.Info("Creando proceso inicial...")
	utils.CrearProcesoInicial(os.Args)

	//  Iniciar planificadores
	utils.Logger.Info("Iniciando planificadores")
	go utils.PlanificadorLargoPlazo()
	go utils.PlanificadorCortoPlazo()
	fmt.Println(" Planificador Corto Plazo lanzado desde kernel.go") //  VERIFICACIÓN

	//  Mantener main vivo
	select {}
}
