package utils

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"io/ioutil"
	"log"
	"net/http"
	"os"
	"path/filepath"

	"strconv"
	"sync"
	"time"

	"github.com/sisoputnfrba/tp-golang/kernel/globals"
)

// -----------------------------------------------------------------------------
// Crear proceso inicial cuando arranca el Kernel
// -----------------------------------------------------------------------------

func CrearProcesoInicial(args []string) {
	if len(args) < 3 {
		log.Fatal(" Se requieren 2 argumentos: [archivo_pseudocodigo] [tamanio_proceso]")
	}

	// Parsear argumentos
	archivoRelativo := args[1]
	tamanio, err := strconv.Atoi(args[2])
	if err != nil {
		log.Fatalf("error creando proceso")
	}

	// Obtener ruta absoluta del archivo
	archivoAbs, err := filepath.Abs(archivoRelativo)
	if err != nil {
		log.Fatalf(" No se pudo obtener la ruta absoluta del archivo: %v", err)
	}

	// Crear PCB con estado NEW
	pid := ObtenerSiguientePID() // Según consigna: PID inicial 10 (o el que uses como base)
	proceso := CrearPCB(pid, "NEW")
	proceso.Tamanio = tamanio
	proceso.Archivo = archivoAbs

	// Agregar a la Cola NEW
	muColaNew.Lock()
	estabaVacia := len(ColaNew) == 0
	ColaNew = append(ColaNew, proceso)
	muColaNew.Unlock()

	if estabaVacia {
		CanalNew <- struct{}{}
	}

	// Loguear creación
	LogCreacionProceso(pid)
	log.Printf(" Proceso inicial agregado a NEW: %+v", proceso)
}

// -----------------------------------------------------------------------------
// Crear proceso inicial cuando arranca el Kernel
// -----------------------------------------------------------------------------

var contadorPID int
var muPID sync.Mutex

func ObtenerSiguientePID() int {
	muPID.Lock()
	defer muPID.Unlock()
	pid := contadorPID
	contadorPID++
	return pid
}

// -----------------------------------------------------------------------------
// Funciónes para los handshakes
// -----------------------------------------------------------------------------

// Función para hacer Handshake con otros módulos
func HacerHandshake(nombre string, ip string, puerto int) {
	url := fmt.Sprintf("http://%s:%d/handshake", ip, puerto)

	resp, err := http.Get(url)
	if err != nil {
		log.Printf("Error al conectar con %s (%s): %v\n", nombre, url, err)
		return
	}
	defer resp.Body.Close()

	cuerpo, _ := io.ReadAll(resp.Body)
	log.Printf("Handshake con %s: %s\n", nombre, string(cuerpo))
}

func ManejarHandshake(w http.ResponseWriter, r *http.Request) {
	var datos struct {
		Modulo            string `json:"modulo"`
		IP                string `json:"ip"`
		Puerto            int    `json:"puerto"`
		NombreDispositivo string `json:"nombre_dispositivo"` // este es el nombre correcto
	}

	err := json.NewDecoder(r.Body).Decode(&datos)
	if err != nil {
		http.Error(w, "Error leyendo el handshake", http.StatusBadRequest)
		return
	}
	//fmt.Println("el nombre del del dispo es ", datos.NombreDispositivo)
	fmt.Println("el IP del del dispo es ", datos.IP)
	fmt.Println("el puerto del del dispo es ", datos.Puerto)
	fmt.Println("El dispo es ", datos.NombreDispositivo)
	switch datos.Modulo {
	case "Memoria":
		globals.MemoriaListo <- struct{}{}

	case "CPU":
		idCPU := fmt.Sprintf("CPU%d", datos.Puerto) //idCPU := datos.NombreDispositivo
		log.Printf("Guardando proceso en ProcesosEnEjecucion con clave '%s'", idCPU)
		globals.CPUsConectadas[idCPU] = globals.CPURegistrada{
			IP:     datos.IP,
			Puerto: datos.Puerto,
		}
		log.Printf("CPU registrada: %s (%s:%d)", idCPU, datos.IP, datos.Puerto)

		clave := fmt.Sprintf("%s:%d", datos.IP, datos.Puerto)
		LiberarCPU(clave)

	case "IO":
		nuevaIO := globals.DispositivoIO{
			IP:       datos.IP,
			Puerto:   datos.Puerto,
			Nombre:   datos.NombreDispositivo,
			Semaforo: make(chan struct{}, 1),
		}
		nuevaIO.Semaforo <- struct{}{}
		IOsDisponibles <- struct{}{}
		muGlobalsIOSRegistrados.Lock()
		globals.IOSRegistrados = append(globals.IOSRegistrados, nuevaIO)
		muGlobalsIOSRegistrados.Unlock()
		fmt.Println("Los globals registrados son:", globals.IOSRegistrados)

		log.Printf(" IO registrado: %s (%s:%d)", datos.NombreDispositivo, datos.IP, datos.Puerto)
	}

	fmt.Fprintln(w, "Hola, soy el Kernel")
}

// -----------------------------------------------------------------------------
// Función que manda un proceso a Memoria para que lo cree si se puede
// -----------------------------------------------------------------------------
func IniciarProcesoHandler(w http.ResponseWriter, r *http.Request) {
	var datos struct {
		Archivo string `json:"archivo"`
		Tamanio int    `json:"tamanio"`
	}

	if err := json.NewDecoder(r.Body).Decode(&datos); err != nil {
		http.Error(w, "JSON inválido", http.StatusBadRequest)
		return
	}

	/*
		nuevoProceso := CrearPCB(len(ColaNew)+1, "NEW")
		nuevoProceso.Tamanio = datos.Tamanio
		muColaNew.Lock()
		ColaNew = append(ColaNew, nuevoProceso)
		muColaNew.Unlock()
	*/
	muColaNew.Lock()
	pid := len(ColaNew) + 1
	nuevoProceso := CrearPCB(pid, "NEW")
	nuevoProceso.Tamanio = datos.Tamanio
	ColaNew = append(ColaNew, nuevoProceso)
	muColaNew.Unlock()

	log.Printf("Proceso agregado a Cola NEW: %+v\n", nuevoProceso)

	EnviarProcesoAMemoria(nuevoProceso.PID, datos.Tamanio, datos.Archivo)

	w.WriteHeader(http.StatusCreated)
	fmt.Fprintln(w, "Proceso creado y listo en READY")
}

func EnviarProcesoAMemoria(pid int, tamanio int, archivo string) {
	// Crear la estructura esperada por Memoria
	proceso := struct {
		PID     int    `json:"pid"`
		Tamano  int    `json:"tamanio"` // clave que Memoria espera
		Archivo string `json:"archivo"` // ruta al archivo .txt
	}{
		PID:     pid,
		Tamano:  tamanio,
		Archivo: archivo,
	}

	// Serializar a JSON
	jsonData, err := json.Marshal(proceso)
	if err != nil {
		log.Println(" Error al convertir el proceso a JSON:", err)
		return
	}

	// Construir URL a Memoria
	url := fmt.Sprintf("http://%s:%d/init", globals.ConfigGlobal.IPMemoria, globals.ConfigGlobal.PuertoMemoria)
	//url := fmt.Sprintf("http://%s:%d/init", globals.ConfigGlobal.IPMemoria, globals.ConfigGlobal.PuertoMemoria)

	// Hacer POST
	resp, err := http.Post(url, "application/json", bytes.NewBuffer(jsonData))
	if err != nil {
		log.Println(" Error al enviar el proceso a Memoria:", err)
		return
	}
	defer resp.Body.Close()

	// Mostrar respuesta
	body, _ := io.ReadAll(resp.Body)
	log.Printf("Proceso PID %d enviado a Memoria. Respuesta: %s", pid, string(body))
}

// -----------------------------------------------------------------------------
// Funciones de la cola de procesos
// -----------------------------------------------------------------------------

var ColaNew []*PCB                                       //LISTO
var ColaReady []*PCB                                     //LISTO
var ColaBlocked []*PCB                                   //LISTO
var ColasBlockedPorDispositivo = make(map[string][]*PCB) //innnecesario
var CanalReady = make(chan struct{}, 100)
var CanalNew = make(chan struct{}, 100)
var CanalSuspReady = make(chan struct{}, 100)
var CPUsDisponibles = make(chan struct{}, 100)
var ColaSuspBlocked []*PCB //LISTO
var ColaSuspReady []*PCB   //LISTO
var IOsDisponibles = make(chan struct{}, 100)
var PIDsPorDispositivoIO = make(map[string][]int)

var muColaReady sync.Mutex

// Mutex para evitar choque entre que llegue la señal de IO y mandar a susp-blocked
//var muCambioIO sync.Mutex

// var muColas sync.Mutex
var muProcesosEnEjecucion sync.Mutex
var muColaNew sync.Mutex
var muColaBlocked sync.Mutex
var muColaSuspBlocked sync.Mutex
var muColaSuspReady sync.Mutex
var muPIDsPorDispositivoIO sync.Mutex

// var muNuevaCola sync.Mutex
var muCambiarEstado sync.Mutex
var CanalPrueba = make(chan struct{}, 100)

var muGlobalsIOSRegistrados sync.Mutex
var muCancelarSuspension sync.Mutex

var muEstimaciones sync.Mutex

// -----------------------------------------------------------------------------
// funcion cambiadora de estados
// -----------------------------------------------------------------------------

func LiberarCPU(clave string) {
	// 1. Sacar del mapa de procesos en ejecución
	muProcesosEnEjecucion.Lock()
	delete(ProcesosEnEjecucion, clave)
	muProcesosEnEjecucion.Unlock()
	//fmt.Printf("dsps de delete")
	// 2. Liberar token global
	select {
	case CPUsDisponibles <- struct{}{}:
		log.Printf(" Token global liberado para CPU %s", clave)
	default:
		// ya estaba libre
	}
	//fmt.Printf("dsps de cpudispo")
	// 3. Liberar token individual
	if sem, ok := globals.EstadoCPUs[clave]; ok {
		select {
		case sem <- struct{}{}:
			log.Printf(" CPU %s marcada como libre", clave)
		default:
			// ya estaba libre
			fmt.Printf("hi onichan(DEFAULT)")
		}
	}
}

func (pcb *PCB) CambiarEstado(nuevoEstado string) {
	// Si ya está en EXIT, no hacemos nada
	if pcb.EstadoActual == "EXIT" {
		fmt.Printf(" CambiarEstado ignorado para PID %d: ya está en EXIT\n", pcb.PID)
		return
	}

	// Si intenta cambiar al mismo estado, no hacemos nada
	if pcb.EstadoActual == nuevoEstado {
		fmt.Printf(" CambiarEstado ignorado para PID %d: ya está en %s\n", pcb.PID, nuevoEstado)
		return
	}

	ahora := time.Now()

	// Solo afecta MÉTRICAS: sumamos el tiempo en el estado anterior
	if pcb.EstadoActual != "" {
		duracion := ahora.Sub(pcb.InicioEstado).Milliseconds()
		pcb.MetricasTiempo[pcb.EstadoActual] += int(duracion)
	}

	// Solo afecta MÉTRICAS: sumamos una ocurrencia del nuevo estado
	pcb.MetricasContador[nuevoEstado] += 1

	// Loguea el cambio de estado (solo salida por consola/log)
	LogCambioEstado(pcb.PID, pcb.EstadoActual, nuevoEstado)

	// 👇 Estas dos líneas son EXACTAMENTE lo que ya hacías
	pcb.EstadoActual = nuevoEstado
	pcb.InicioEstado = ahora
}

// -----------------------------------------------------------------------------
// Planificador de Largo Plazo: mueve procesos de NEW a READY automáticamente
// -----------------------------------------------------------------------------

//var NotificarPlanificacionLargoPlazo = make(chan struct{}, 1)

//var mutexNew sync.Mutex

func seleccionarPMCP(cola []*PCB) *PCB {
	if len(cola) == 0 {
		return nil
	}
	menor := cola[0]
	for _, p := range cola[1:] {
		if p.Tamanio < menor.Tamanio {
			menor = p
		}
	}
	return menor
}

func PlanificadorLargoPlazo() {
	//go planificadorLargoPlazoDeSusp_Ready
	for {
		fmt.Printf("\n [LARGO PLAZO] Esperando señal en CanalNew\n")
		<-CanalNew

		switch globals.ConfigGlobal.ReadyIngressAlgorithm {
		case "FIFO":
			planificarLargoFIFO()
		case "PMCP":
			go planificarLargoPMCP()
		default:
			fmt.Printf(" Algoritmo de largo plazo inválido: %s\n", globals.ConfigGlobal.ReadyIngressAlgorithm)
			continue
		}
		fmt.Printf("Switch ingresó con ReadyIngressAlgorithm='%s'\n", globals.ConfigGlobal.ReadyIngressAlgorithm)
	}
}

func planificarLargoFIFO() {
	muColaSuspReady.Lock()
	haySuspReady := len(ColaSuspReady) > 0
	muColaSuspReady.Unlock()

	if haySuspReady {
		fmt.Println(" No se puede admitir de NEW: hay procesos en SUSP READY")
		return
	}
	muColaNew.Lock()
	if len(ColaNew) == 0 {
		muColaNew.Unlock()
		fmt.Println("No hay procesos en NEW")
		return
	}
	proceso := ColaNew[0]

	if !HayMemoriaDisponible(proceso.Tamanio) {
		muColaNew.Unlock()
		fmt.Println(" No hay memoria suficiente para admitir NEW")
		return
	}
	ColaNew = ColaNew[1:]

	muColaNew.Unlock()
	if EnviarProcesoAMemoriaYConfirmar(proceso) {
		muCambiarEstado.Lock()
		proceso.CambiarEstado("READY")
		muCambiarEstado.Unlock()
		muColaReady.Lock()
		ColaReady = append(ColaReady, proceso)
		muColaReady.Unlock()
		CanalReady <- struct{}{}
		fmt.Printf("Proceso PID %d admitido a READY con tamaño %d\n", proceso.PID, proceso.Tamanio)
	} else {
		fmt.Printf(" Memoria rechazó iniciar PID %d → deteniendo ciclo de admisión\n", proceso.PID)
	}
}

func planificarLargoPMCP() {
	muColaSuspReady.Lock()
	haySuspReady := len(ColaSuspReady) > 0
	muColaSuspReady.Unlock()
	if haySuspReady {
		fmt.Println(" No se puede admitir de NEW: hay procesos en SUSP READY")
		return
	}

	muColaNew.Lock()
	colaNewVacia := len(ColaNew) == 0
	muColaNew.Unlock()
	if colaNewVacia {
		fmt.Println(" Cola NEW vacía, nada que planificar")
		return
	}

	//time.Sleep(5000 * time.Millisecond)
	for {
		muColaNew.Lock()
		menor := seleccionarPMCP(ColaNew)
		muColaNew.Unlock()
		if menor == nil {
			fmt.Println(" No hay más procesos seleccionables en NEW")
			break
		}
		if !HayMemoriaDisponible(menor.Tamanio) {
			fmt.Println(" No hay más memoria disponible, deteniendo admisión PMCP")
			break
		}
		muColaNew.Lock()
		ColaNew = removerDeCola(ColaNew, menor)
		muColaNew.Unlock()

		if EnviarProcesoAMemoriaYConfirmar(menor) {
			muCambiarEstado.Lock()
			menor.CambiarEstado("READY")
			muCambiarEstado.Unlock()
			muColaReady.Lock()
			ColaReady = append(ColaReady, menor)
			CanalReady <- struct{}{}
			muColaReady.Unlock()
			fmt.Printf(" Proceso PID %d admitido a READY con tamaño %d\n", menor.PID, menor.Tamanio)
		} else {
			fmt.Printf(" Memoria rechazó iniciar PID %d → deteniendo ciclo de admisión\n", menor.PID)
			break
		}
	}
}

func EnviarProcesoAMemoriaYConfirmar(p *PCB) bool {
	url := fmt.Sprintf("http://%s:%d/init", globals.ConfigGlobal.IPMemoria, globals.ConfigGlobal.PuertoMemoria)

	body, _ := json.Marshal(map[string]interface{}{
		"pid":     p.PID,
		"tamanio": p.Tamanio,
		"archivo": p.Archivo,
	})

	resp, err := http.Post(url, "application/json", bytes.NewBuffer(body))
	if err != nil {
		log.Printf(" Error al enviar proceso PID %d a /init: %v", p.PID, err)
		return false
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		log.Printf(" Memoria devolvió error al crear PID %d (status %d)", p.PID, resp.StatusCode)
		return false
	}

	log.Printf(" Proceso PID %d creado exitosamente en Memoria (/init)", p.PID)
	return true
}

// -----------------------------------------------------------------------------
// Planificador de corto  Plazo: kernel le pasa un proceso a CPU para que empiece a ejecutarlo.
// -----------------------------------------------------------------------------

// var ProcesoEnCPU *PCB
var ProcesosEnEjecucion = make(map[string]*PCB)

func DespacharProcesoACPU(pcb *PCB, ip string, puerto int) bool {
	pcb.IP = ip
	pcb.Puerto = puerto
	// Serializar el PCB
	jsonData, err := json.Marshal(pcb)
	if err != nil {
		log.Println("Error serializando PCB:", err)
		return false
	}

	// Construir la URL de la CPU
	url := fmt.Sprintf("http://%s:%d/exec", ip, puerto)

	// Guardar el proceso en el mapa global como en ejecución
	clave := fmt.Sprintf("%s:%d", ip, puerto)
	muProcesosEnEjecucion.Lock()
	ProcesosEnEjecucion[clave] = pcb
	muProcesosEnEjecucion.Unlock()
	// Enviar el POST a la CPU
	resp, err := http.Post(url, "application/json", bytes.NewBuffer(jsonData))
	if err != nil {
		log.Printf("Error enviando proceso a CPU %s:%d: %v", ip, puerto, err)
		// Limpieza en caso de error
		LiberarCPU(clave)
		return false
	}
	defer resp.Body.Close()

	log.Printf("Proceso PID %d despachado a CPU %s:%d", pcb.PID, ip, puerto)
	muCambiarEstado.Lock()
	pcb.CambiarEstado("RUNNING")
	muCambiarEstado.Unlock()
	return true
}

// -------------------------------------------
// --------------------CORTO PLAZO------------
// -------------------------------------------

func PlanificadorCortoPlazo() {
	fmt.Println("Planificador Corto Plazo INICIADO") // VERIFICACIÓN
	for {
		<-CanalReady
		log.Printf(" Señal recibida en CanalReady (PlanificadorCortoPlazo)")

		switch globals.ConfigGlobal.SchedulerAlgorithm {
		case "FIFO":
			fmt.Println(" Entrando a planificarFIFO desde Corto Plazo") // VERIFICACIÓN
			/*go*/ planificarFIFO()
		case "SJF":
			/*go*/ planificarSJF()
		case "SRT":
			/*go*/ planificarSRT()
		default:
			log.Printf("Algoritmo desconocido en config: %s", globals.ConfigGlobal.SchedulerAlgorithm)
		}
	}
}

//var muPlanificadorCorto sync.Mutex

func planificarFIFO() {
	//muPlanificadorCorto.Lock()
	//defer muPlanificadorCorto.Unlock()
	fmt.Println("\nIniciando planificarFIFO")

	var proceso *PCB

	// Elegir proceso READY (ya se sabe que hay al menos uno, porque CanalReady despertó)
	fmt.Printf(" ColaReady LEN antes de elegir: %d\n", len(ColaReady))
	//muNuevaCola.Lock()
	nuevaCola := []*PCB{}
	//muNuevaCola.Unlock()
	muColaReady.Lock()
	for len(ColaReady) > 0 {
		candidato := ColaReady[0]
		ColaReady = ColaReady[1:]
		fmt.Printf("🔎 Inspeccionando PID=%d Estado=%s\n", candidato.PID, candidato.EstadoActual)
		muCambiarEstado.Lock()
		if candidato.EstadoActual == "READY" {
			proceso = candidato
			fmt.Printf(" Seleccionado PID=%d\n", candidato.PID)
			muCambiarEstado.Unlock()
			break
		}
		muCambiarEstado.Unlock()
		//muNuevaCola.Lock()
		nuevaCola = append(nuevaCola, candidato)
		//muNuevaCola.Unlock()

		fmt.Printf("DESCARTADO PID=%d en estado %s\n", candidato.PID, candidato.EstadoActual)
	}
	ColaReady = append(nuevaCola, ColaReady...)
	muColaReady.Unlock()

	if proceso == nil {
		fmt.Println(" ColaReady vacía o sin procesos válidos")
		return
	}

	fmt.Printf(" Esperando CPU disponible para PID=%d\n", proceso.PID)
	<-CPUsDisponibles

	// Intentar encontrar CPU realmente libre
	dispatched := false
	for id, cpu := range globals.CPUsConectadas {
		clave := fmt.Sprintf("%s:%d", cpu.IP, cpu.Puerto)

		muProcesosEnEjecucion.Lock()
		_, enUso := ProcesosEnEjecucion[clave]
		muProcesosEnEjecucion.Unlock()

		if enUso {
			fmt.Printf("CPU OCUPADA, SIGUIENTE\n")
			continue
		}

		fmt.Printf(" CPU LIBRE - Intentando despachar\n")
		if DespacharProcesoACPU(proceso, cpu.IP, cpu.Puerto) {
			//muProcesosEnEjecucion.Lock()
			//ProcesosEnEjecucion[clave] = proceso
			//muProcesosEnEjecucion.Unlock()

			//muCambiarEstado.Lock()
			//proceso.CambiarEstado("RUNNING")
			//muCambiarEstado.Unlock()
			log.Printf(" Proceso PID %d despachado a %s (%s:%d)", proceso.PID, id, cpu.IP, cpu.Puerto)
			dispatched = true
		}
		break
	}

	if !dispatched {
		fmt.Println(" No encontré CPU libre tras obtener token. Reencolando...")
		muColaReady.Lock()
		ColaReady = append([]*PCB{proceso}, ColaReady...)
		muColaReady.Unlock()
		// DEVOLVER EL TOKEN porque no se usó
		CPUsDisponibles <- struct{}{}
		// Y volver a esperar CanalReady en el planificador general
	}
}

func planificarSJF() {
	//muPlanificadorCorto.Lock()
	//defer muPlanificadorCorto.Unlock()
	fmt.Println("\nIniciando planificarSJF")

	fmt.Printf("[DEBUG] ColaReady LEN=%d\n", len(ColaReady))
	for _, p := range ColaReady {
		fmt.Printf("   PID=%d Estado=%s Estimación=%.2f\n", p.PID, p.EstadoActual, p.EstimadoRafaga)
	}

	var proceso *PCB

	// Elegir proceso con menor estimación
	//fmt.Printf(" ColaReady LEN antes de elegir: %d\n", len(ColaReady))

	muColaReady.Lock()
	candidato := seleccionarSJF(ColaReady)
	if candidato != nil {
		ColaReady = removerDeCola(ColaReady, candidato)
		muCambiarEstado.Lock()
		if candidato.EstadoActual == "READY" {
			proceso = candidato
			fmt.Printf(" Seleccionado PID=%d con estimación %.2f\n", proceso.PID, proceso.EstimadoRafaga)
		}
		//fmt.Printf("antes del unlock1")
		muCambiarEstado.Unlock()
		//fmt.Printf("dsps del unlock1")
	}
	//fmt.Printf("antes del unlock2")
	muColaReady.Unlock()
	//fmt.Printf("dsps del unlock2")
	if proceso == nil {
		fmt.Println(" No hay proceso READY disponible en ColaReady")
		return
	}

	fmt.Printf(" Esperando token global de CPU disponible para PID=%d\n", proceso.PID)
	<-CPUsDisponibles

	dispatched := false
	//var clave string
	for id, cpu := range globals.CPUsConectadas {
		clave := fmt.Sprintf("%s:%d", cpu.IP, cpu.Puerto)
		// 🔁 Intentar usar la CPU mediante semáforo
		muProcesosEnEjecucion.Lock()
		_, enUso := ProcesosEnEjecucion[clave]
		muProcesosEnEjecucion.Unlock()

		if enUso {
			fmt.Printf("⛔ CPU %s ocupada\n", clave)
			continue
		}

		fmt.Printf(" ✅ CPU %s libre - Intentando despachar\n", clave)

		if DespacharProcesoACPU(proceso, cpu.IP, cpu.Puerto) {
			log.Printf(" [SJF] PID %d despachado a %s (%s:%d) con estimación %.2f", proceso.PID, id, cpu.IP, cpu.Puerto, proceso.EstimadoRafaga)
			dispatched = true
		}
		if dispatched {
			break
		}
	}

	if !dispatched {
		fmt.Println(" No encontré CPU libre tras obtener token. Reencolando...")
		muColaReady.Lock()
		ColaReady = append([]*PCB{proceso}, ColaReady...)
		muColaReady.Unlock()
		//LiberarCPU(clave)
		CPUsDisponibles <- struct{}{} // Devolver token global
	}
}

func intentarDesalojar() {
	// Buscar el mejor proceso en READY
	muColaReady.Lock()
	mejorReady := seleccionarSJF(ColaReady) // usa EstimadoRafaga directamente
	muColaReady.Unlock()

	if mejorReady == nil {
		return
	}
	fmt.Printf("ANTES DE LOS SEMAFOROS BIEN DE ATREVEDELI")
	muProcesosEnEjecucion.Lock()
	defer muProcesosEnEjecucion.Unlock()

	for idCPU, enCPU := range ProcesosEnEjecucion {
		// Asegurarse que esté en RUNNING (puede haberse devuelto ya)
		//if !estaEnEjecucion(enCPU) {
		//	continue
		//}

		// Calcular estimación restante del proceso en CPU
		muEstimaciones.Lock()
		estimacionCPU := estimacionRestanteSRT(enCPU)
		estimacionReady := mejorReady.EstimadoRafaga
		muEstimaciones.Unlock()

		fmt.Printf("Comparando: READY PID=%d (%.2f) vs CPU PID=%d (%.2f)\n",
			mejorReady.PID, estimacionReady, enCPU.PID, estimacionCPU)

		if estimacionReady < estimacionCPU {
			fmt.Printf("Desalojo: PID=%d interrumpe a PID=%d (en CPU %s)\n",
				mejorReady.PID, enCPU.PID, idCPU)

			LogDesalojoSJF(enCPU.PID)
			EnviarInterrupcionCPU(idCPU, enCPU.PID)
			return // solo se interrumpe uno a la vez
		}
	}
}

func estimacionRestanteSRT(p *PCB) float64 {
	restante := p.EstimadoRafaga - float64(p.TiempoUsado)
	if restante < 0 {
		restante = 0
	}
	return restante
}

func planificarSRT() {
	fmt.Println("\n🧠 Iniciando planificarSRT")

	// Paso 1: Evaluar si corresponde desalojar a algún proceso en ejecución
	//fmt.Printf("intentando desalojar por planificarSRT")
	//intentarDesalojar()

	// Paso 2: Si no se interrumpió a nadie, despachar como en SJF
	planificarSJF()
}

/*
func planificarSRT() {
	//muPlanificadorCorto.Lock()
	//defer muPlanificadorCorto.Unlock()
	fmt.Println("\nIniciando planificarSRT")

	// Chequear si hay que desalojar algún proceso
	muColaReady.Lock()
	mejorReady := seleccionarSJF(ColaReady)
	muColaReady.Unlock()
	if mejorReady != nil {
		muProcesosEnEjecucion.Lock()
		for idCPU, enCPU := range ProcesosEnEjecucion {
			fmt.Printf("-------------------------ENTRE AL FOR----------------------------")
			muEstimaciones.Lock()
			rafagaEnCPU := estimacionRestanteSRT(enCPU)
			rafagaReady := mejorReady.EstimadoRafaga
			muEstimaciones.Unlock()

			fmt.Printf("Comparando: Ready PID=%d (%.2f) vs CPU PID=%d (%.2f)\n",
				mejorReady.PID, rafagaReady,
				enCPU.PID, rafagaEnCPU)

			if rafagaReady < rafagaEnCPU {
				fmt.Printf(" Desalojando PID=%d (CPU=%s) por PID=%d con mejor estimación %.2f\n", enCPU.PID, idCPU, mejorReady.PID, rafagaReady)
				LogDesalojoSJF(enCPU.PID)
				EnviarInterrupcionCPU(idCPU, enCPU.PID)
				muProcesosEnEjecucion.Unlock()
				return

			}
		}
		muProcesosEnEjecucion.Unlock()

	}
	// Reutilizamos la lógica de SJF para despachar al mejor proceso
	planificarSJF()
}*/

// FUNCIONES QUE USAN LOS PLANIS

func seleccionarSJF(cola []*PCB) *PCB {

	if len(cola) == 0 {
		return nil
	}
	elegido := cola[0]
	muEstimaciones.Lock()

	for _, p := range cola[1:] {
		if p.EstimadoRafaga < elegido.EstimadoRafaga {
			elegido = p
		}
	}
	fmt.Printf("JUSTO ANTES DE UNLOCK")
	muEstimaciones.Unlock()

	return elegido
}

func removerDeCola(cola []*PCB, objetivo *PCB) []*PCB {
	nuevaCola := []*PCB{}
	for _, p := range cola {
		if p != objetivo {
			nuevaCola = append(nuevaCola, p)
		}
	}
	return nuevaCola
}
func removerPID(lista []int, pid int) []int {
	nueva := []int{}
	for _, p := range lista {
		if p != pid {
			nueva = append(nueva, p)
		}
	}
	return nueva
}

func EnviarInterrupcionCPU(idCPU string, pid int) {
	url := fmt.Sprintf("http://%s/interrumpir?pid=%d", idCPU, pid)
	_, err := http.Get(url)
	if err != nil {
		log.Printf(" Error enviando interrupción a CPU %s: %v", idCPU, err)
	} else {
		log.Printf(" Interrupción enviada a CPU %s", idCPU)
	}
}

// -----------------------------------------------------------------------------
// running-->blocked
// -----------------------------------------------------------------------------
func DispositivoConectado(dispositivo string) bool {
	muGlobalsIOSRegistrados.Lock()
	for _, disp := range globals.IOSRegistrados {
		if disp.Nombre == dispositivo {
			muGlobalsIOSRegistrados.Unlock()
			return true
		}
	}
	muGlobalsIOSRegistrados.Unlock()
	return false
}

func DatosDispositivoLibre(dispositivo string, pid int) *globals.DispositivoIO {
	fmt.Println("Los IOs Registrados al momento de pedir son:", globals.IOSRegistrados) //Prueba
	// Busca un IORegistrado del tipo de dispositivo deseado que esté libre
	//Antes revisaba una vez y si no encontraba se quedaba esperando a la primera del tipo
	// VOLVER ACÁ
	<-IOsDisponibles
	muGlobalsIOSRegistrados.Lock()

	for i := range globals.IOSRegistrados {
		d := &globals.IOSRegistrados[i]
		if d.Nombre != dispositivo {
			continue
		}
		// Intentar reservar el semáforo
		select {
		case <-d.Semaforo:
			muGlobalsIOSRegistrados.Unlock()
			fmt.Printf("En DatosDispLibre pudo pedir el semáforo 1 por PID %d", pid) //Prueba
			return d

		default:
			continue
		}
	}
	muGlobalsIOSRegistrados.Unlock()

	/*//Si no encontró uno libre, se queda esperando a uno con el mismo nombre //Ya no debería hacer falta por el channel
	muGlobalsIOSRegistrados.Lock()
	for i := range globals.IOSRegistrados {
		punteroAIORegistrado := &globals.IOSRegistrados[i]
		if punteroAIORegistrado.Nombre != dispositivo {
			continue
		}
		muGlobalsIOSRegistrados.Unlock()
		fmt.Printf("En DatosDispLibre quiere pedir el semáforo 2 por PID %d", pid) //Prueba
		<-punteroAIORegistrado.Semaforo
		fmt.Printf("En DatosDispLibre pudo pedir el semáforo 2 por PID %d", pid) //Prueba
		return punteroAIORegistrado
	}
	muGlobalsIOSRegistrados.Unlock()
	*/
	return nil
	/*
		//Prototipo de función
		contadorIOsDelTipo := 0
		for {
			contadorIOsDelTipo = 0
			muGlobalsIOSRegistrados.Lock()
			for i := range globals.IOSRegistrados {
				d := &globals.IOSRegistrados[i]
				if d.Nombre != dispositivo {
					continue
				}
				contadorIOsDelTipo++
				// Intentar reservar el semáforo
				select {
				case <-d.Semaforo:
					muGlobalsIOSRegistrados.Unlock()
					fmt.Printf("En DatosDispLibre pudo pedir el semáforo 1 por PID %d", pid) //Prueba
					return d

				default:
					continue
				}
			}
			muGlobalsIOSRegistrados.Unlock()
			if contadorIOsDelTipo == 0 {
				return nil
			}
		}
	*/
}

// Para quitar de los dispositivos libres cuando se desconecta el IO
func QuitarDispositivo(s []globals.DispositivoIO, nombre string, ip string, puerto int) []globals.DispositivoIO {
	for i, disp := range s {
		if disp.Nombre == nombre && disp.IP == ip && disp.Puerto == puerto {
			fmt.Println("Dispositivo Quitado")
			s = append(s[:i], s[i+1:]...)
			return s
		}
	}
	return s
}

func EnviarIO(dispositivo string, pid int, tiempo int, disp *globals.DispositivoIO) {
	pedido := struct {
		PID         int    `json:"pid"`
		Dispositivo string `json:"dispositivo"`
		Tiempo      int    `json:"tiempo"`
	}{
		PID:         pid,
		Dispositivo: dispositivo,
		Tiempo:      tiempo,
	}
	jsonData, _ := json.Marshal(pedido)
	url := fmt.Sprintf("http://%s:%d/io", disp.IP, disp.Puerto)
	resp, err := http.Post(url, "application/json", bytes.NewBuffer(jsonData))
	if err != nil {
		log.Println("Error al enviar IO:", err)
		return
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	log.Printf("Respuesta de IO: %s", string(body))
}

func MuerteIO(w http.ResponseWriter, r *http.Request) {
	var data struct {
		Dispositivo string `json:"io"`
		IP          string `json:"ip"`
		Puerto      int    `json:"puerto"`
		PID         int    `json:"pid"`
		Tiempo      int    `json:"tiempo"`
	}

	if err := json.NewDecoder(r.Body).Decode(&data); err != nil {
		http.Error(w, "Solicitud inválida", http.StatusBadRequest)
		return
	}
	//Prueba:
	fmt.Printf("El nombre es %s, el ip es %s y el puerto es %d. \n", data.Dispositivo, data.IP, data.Puerto)
	fmt.Printf("Del proceso que tenía el PID es: %d, el tiempo es: %d. \n", data.PID, data.Tiempo) //Prueba
	muGlobalsIOSRegistrados.Lock()
	for i := range globals.IOSRegistrados {
		d := &globals.IOSRegistrados[i]
		if d.Nombre == data.Dispositivo && d.IP == data.IP && d.Puerto == data.Puerto {
			/*
				if data.Tiempo != 0 {
					select {
					case d.Semaforo <- struct{}{}: //En realidad lo hace primero desde IoFinalizadoHandler, así que debería pasar al default
						<-IOsDisponibles
					default:
					}
				}
			*/
			break
		}
	}
	globals.IOSRegistrados = QuitarDispositivo(globals.IOSRegistrados, data.Dispositivo, data.IP, data.Puerto) //Lo movimos un poco más arriba para evitar casos extremos
	muGlobalsIOSRegistrados.Unlock()
	fmt.Println("Los globals registrados son:", globals.IOSRegistrados)
	log.Printf(" Recibido Muerte de IO para %s, %s, %d.", data.Dispositivo, data.IP, data.Puerto)
	if !DispositivoConectado(data.Dispositivo) {
		matarProcesosBloqueadosPorIO(data.Dispositivo)
	} else {
		if data.Tiempo != 0 {
			// Ahora busca en colaBlocked y en colaSuspBlocked de manera similar a iofinalizado
			// 1 Si estaba en BLOCKED → pasa a READY y se cancela su suspensión
			muColaBlocked.Lock()

			for i, p := range ColaBlocked {
				if p.PID == data.PID {

					ColaBlocked = append(ColaBlocked[:i], ColaBlocked[i+1:]...)
					muColaBlocked.Unlock()
					//  Check importante
					muCambiarEstado.Lock()
					if p.EstadoActual == "EXIT" {
						fmt.Printf(" Handler IO: PID %d ya está en EXIT, no se encola a EXIT.\n", p.PID)
						w.WriteHeader(http.StatusOK)
						muCambiarEstado.Unlock()
						return
					}
					muCambiarEstado.Unlock()
					muCambiarEstado.Lock()
					p.CambiarEstado("EXIT")
					muCambiarEstado.Unlock()

					muPIDsPorDispositivoIO.Lock()
					PIDsPorDispositivoIO[data.Dispositivo] = removerPID(PIDsPorDispositivoIO[data.Dispositivo], p.PID)
					muPIDsPorDispositivoIO.Unlock()

					LogFinProceso(p.PID)
					// Loguear métricas
					metricas := make(map[string]struct{ Count, Time int })
					for estado, count := range p.MetricasContador {
						metricas[estado] = struct{ Count, Time int }{
							Count: count,
							Time:  p.MetricasTiempo[estado],
						}
					}

					LogMetricasEstado(p.PID, metricas)
					NotificarFinProcesoAMemoria(p.PID)
					muColaReady.Lock()
					ColaReady = removerDeColaPorPID(ColaReady, p.PID)
					muColaReady.Unlock()
					//LiberarCPU(clave) //Pruebo comentarlo

					// Cancelar timer de suspensión si estaba corriendo
					muCancelarSuspension.Lock()
					if p.CancelarSuspension != nil {

						close(p.CancelarSuspension)
						p.CancelarSuspension = nil
					}
					muCancelarSuspension.Unlock()
					select {
					case CanalReady <- struct{}{}:
						// Aviso si estaba vacío
					default:
						// No hago nada si ya estaba con señal pendiente
					}

					w.WriteHeader(http.StatusOK)
					return
				}
			}
			muColaBlocked.Unlock()

			// 2 Si el proceso estaba en SUSP_BLOCKED → pasa a SUSP_READY
			muColaSuspBlocked.Lock()

			for i, p := range ColaSuspBlocked {
				if p.PID == data.PID {

					ColaSuspBlocked = append(ColaSuspBlocked[:i], ColaSuspBlocked[i+1:]...)
					muColaSuspBlocked.Unlock()

					muCambiarEstado.Lock()
					p.CambiarEstado("EXIT")
					muCambiarEstado.Unlock()
					LogFinProceso(p.PID)
					// Loguear métricas
					metricas := make(map[string]struct{ Count, Time int })
					for estado, count := range p.MetricasContador {
						metricas[estado] = struct{ Count, Time int }{
							Count: count,
							Time:  p.MetricasTiempo[estado],
						}
					}
					LogMetricasEstado(p.PID, metricas)
					NotificarFinProcesoAMemoria(p.PID)
					muColaReady.Lock()
					ColaReady = removerDeColaPorPID(ColaReady, p.PID)
					muColaReady.Unlock()
					//LiberarCPU(clave) //Prueba comentar

					//  Intentar traerlo a memoria
					<-CanalPrueba
					VerificarAdmisiones()
					w.WriteHeader(http.StatusOK)
					return
				}
			}
			muColaSuspBlocked.Unlock()

			log.Printf("PID %d no encontrado ni en BLOCKED ni en SUSP_BLOCKED", data.PID)
		}
	}

	w.WriteHeader(http.StatusOK) //No estoy seguro de si es necesario o no

}

// -----------------------------------------------------------------------------
// Estructura y función para leer config.json
// -----------------------------------------------------------------------------

func LeerConfig(path string) globals.Config {
	data, err := os.ReadFile(path)
	if err != nil {
		panic("No se pudo leer el archivo de configuración: " + err.Error())
	}

	var config globals.Config
	err = json.Unmarshal(data, &config)
	if err != nil {
		panic("Error al parsear config.json: " + err.Error())
	}

	return config
}

func CargarConfig(ruta string) globals.Config {
	var config globals.Config
	archivo, err := os.Open(ruta)
	if err != nil {
		log.Fatalf("No se pudo abrir el archivo de configuración: %v", err)
	}
	defer archivo.Close()

	bytes, err := ioutil.ReadAll(archivo)
	if err != nil {
		log.Fatalf("No se pudo leer el archivo de configuración: %v", err)
	}

	err = json.Unmarshal(bytes, &config)
	if err != nil {
		log.Fatalf("No se pudo parsear el archivo de configuración: %v", err)
	}

	return config
}

// -----------------------------------------------------------------------------
// EJECUCION DE INSTRUCCIONES
// -----------------------------------------------------------------------------
/*
func EnviarInterrupcion(ip string, puerto int) {
	url := fmt.Sprintf("http://%s:%d/interrupt", ip, puerto)
	resp, err := http.Post(url, "application/json", nil)
	if err != nil {
		log.Printf("Error enviando interrupción a CPU %s:%d → %v", ip, puerto, err)
		return
	}
	defer resp.Body.Close()
	log.Printf("Interrupción enviada a CPU %s:%d", ip, puerto)
}*/

func ProcesoDesdeCPUHandler(w http.ResponseWriter, r *http.Request) {
	var datos struct {
		PID         int    `json:"pid"`
		Motivo      string `json:"motivo"`
		PC          int    `json:"pc"`
		CPU         string `json:"cpu"`
		Puerto      string `json:"puerto"`
		Dispositivo string `json:"dispositivo"`
		Tiempo      int    `json:"tiempo"`
		Duracion    int64  `json:"duracion"`
	}

	if err := json.NewDecoder(r.Body).Decode(&datos); err != nil {
		http.Error(w, "JSON inválido", http.StatusBadRequest)
		return
	}

	fmt.Printf(" Recibido de CPU %s (puerto %s): PID=%d motivo=%s PC=%d\n", datos.CPU, datos.Puerto, datos.PID, datos.Motivo, datos.PC)

	puertoInt, _ := strconv.Atoi(datos.Puerto)
	clave := fmt.Sprintf("%s:%d", datos.CPU, puertoInt)

	muProcesosEnEjecucion.Lock()
	proceso := ProcesosEnEjecucion[clave]
	muProcesosEnEjecucion.Unlock()

	switch globals.ConfigGlobal.SchedulerAlgorithm {

	case "SJF":
		// Solo recalculamos estimación cuando termina una ráfaga
		if datos.Motivo == "IO" || datos.Motivo == "DUMP_MEMORY" || datos.Motivo == "EXIT" {
			manejarDevolucionDeCPU(proceso)
		}

	case "SRT":
		// Si finalizó ráfaga o fue desalojado, recalculamos
		if datos.Motivo == "IO" || datos.Motivo == "DUMP_MEMORY" || datos.Motivo == "INTERRUPCION" {
			manejarDevolucionDeCPU(proceso)
		}

		// Si es una instrucción intermedia, evaluamos desalojo
		if datos.Motivo == "NOOP" || datos.Motivo == "READ" || datos.Motivo == "WRITE" {
			intentarDesalojar()
		}
	}

	switch datos.Motivo {
	case "INTERRUPCION":
		log.Printf("🔁 Proceso PID %d fue interrumpido por desalojo. PC=%d", proceso.PID, datos.PC)

		proceso.PC = datos.PC
		muCambiarEstado.Lock()
		proceso.CambiarEstado("READY")
		muCambiarEstado.Unlock()
		//fmt.Printf("antes de sem ready")
		muColaReady.Lock()
		ColaReady = append(ColaReady, proceso)
		muColaReady.Unlock()
		//fmt.Printf("antes de liberar")
		LiberarCPU(clave)
		//fmt.Printf("Luego de liberar")
		select {
		case CanalReady <- struct{}{}:
		default:
		}

	case "NOOP", "NO_OP":
		reencolarSiCorresponde(proceso)
	case "EXIT":
		muCambiarEstado.Lock()
		proceso.CambiarEstado("EXIT")
		muCambiarEstado.Unlock()
		// Loguear fin de proceso
		LogFinProceso(proceso.PID)

		// Loguear métricas
		metricas := make(map[string]struct{ Count, Time int })
		for estado, count := range proceso.MetricasContador {
			metricas[estado] = struct{ Count, Time int }{
				Count: count,
				Time:  proceso.MetricasTiempo[estado],
			}
		}
		LogMetricasEstado(proceso.PID, metricas)

		// Notificar a Memoria
		NotificarFinProcesoAMemoria(proceso.PID)
		muColaReady.Lock()
		ColaReady = removerDeColaPorPID(ColaReady, proceso.PID)
		muColaReady.Unlock()
		LiberarCPU(clave)

		//  Verificar si hay procesos pendientes en READY
		muColaReady.Lock()
		
		if len(ColaReady) > 0 {
			log.Printf(" Hay procesos en READY al terminar PID %d. Notificando planificador.", datos.PID)
			select {
			case CanalReady <- struct{}{}:
				// Aviso si estaba vacío
			default:
				// No hago nada si ya estaba con señal pendiente
			}
		}
		muColaReady.Unlock()

		// 🌱 Intentar replanificar (ingresar procesos desde swap o new)
		VerificarAdmisiones()

	case "IO", "I/O":
		// Validar que exista el dispositivo

		if !DispositivoConectado(datos.Dispositivo) {
			log.Printf("Dispositivo IO inválido solicitado: %s", datos.Dispositivo)
			muCambiarEstado.Lock()
			proceso.CambiarEstado("EXIT")
			muCambiarEstado.Unlock()
			LogFinProceso(proceso.PID)
			// Loguear métricas
			metricas := make(map[string]struct{ Count, Time int })
			for estado, count := range proceso.MetricasContador {
				metricas[estado] = struct{ Count, Time int }{
					Count: count,
					Time:  proceso.MetricasTiempo[estado],
				}
			}

			LogMetricasEstado(proceso.PID, metricas)
			NotificarFinProcesoAMemoria(proceso.PID)
			muColaReady.Lock()
			ColaReady = removerDeColaPorPID(ColaReady, proceso.PID)
			muColaReady.Unlock()
			LiberarCPU(clave)
			muColaReady.Lock()
			if len(ColaReady) > 0 {
				log.Printf(" Hay procesos en READY al terminar PID %d. Notificando planificador.", datos.PID)
				select {
				case CanalReady <- struct{}{}:
					// Aviso si estaba vacío
				default:
					// No hago nada si ya estaba con señal pendiente
				}
			}
			muColaReady.Unlock()

			// 🌱 Intentar replanificar (ingresar procesos desde swap o new)
			VerificarAdmisiones()
			return
		}
		// Prototipo de mapa lo agrega acá
		muPIDsPorDispositivoIO.Lock()
		PIDsPorDispositivoIO[datos.Dispositivo] = append(PIDsPorDispositivoIO[datos.Dispositivo], datos.PID)
		muPIDsPorDispositivoIO.Unlock()
		LogSyscall(proceso.PID, "IO")
		// Cambiar a estado BLOQUEADO
		proceso.PC = datos.PC
		muCambiarEstado.Lock()
		proceso.CambiarEstado("BLOCKED")
		muCambiarEstado.Unlock()
		go iniciarTimerSuspension(proceso)
		select {
		case CanalReady <- struct{}{}:

			// Aviso si estaba vacío
		default:
			// No hago nada si ya estaba con señal pendiente
		}
		LiberarCPU(clave)

		// Encolar en la cola específica del dispositivo
		fmt.Printf("En CPUH va a agregar a cola blocked") //Prueba
		muColaBlocked.Lock()
		ColaBlocked = append(ColaBlocked, proceso)
		muColaBlocked.Unlock()

		ColasBlockedPorDispositivo[datos.Dispositivo] = append(ColasBlockedPorDispositivo[datos.Dispositivo], proceso)
		// Enviar al módulo IO
		fmt.Printf("En CPUH agregó a cola blocked")                 //Prueba
		disp := DatosDispositivoLibre(datos.Dispositivo, datos.PID) // PruebaLa cambio un toque solo para DEBUG (En realidad solo debería tomar datos.Dispositivo)
		if disp == nil {
			log.Printf("No hay IO disponible de tipo %s", datos.Dispositivo)
			log.Printf("Dispositivo IO inválido solicitado: %s", datos.Dispositivo)
			muCambiarEstado.Lock()
			proceso.CambiarEstado("EXIT")
			muCambiarEstado.Unlock()
			LogFinProceso(proceso.PID)
			// Loguear métricas
			metricas := make(map[string]struct{ Count, Time int })
			for estado, count := range proceso.MetricasContador {
				metricas[estado] = struct{ Count, Time int }{
					Count: count,
					Time:  proceso.MetricasTiempo[estado],
				}
			}

			LogMetricasEstado(proceso.PID, metricas)
			NotificarFinProcesoAMemoria(proceso.PID)
			muColaReady.Lock()
			ColaReady = removerDeColaPorPID(ColaReady, proceso.PID)
			muColaReady.Unlock()
			LiberarCPU(clave)
			muColaReady.Lock()
			if len(ColaReady) > 0 {
				log.Printf(" Hay procesos en READY al terminar PID %d. Notificando planificador.", datos.PID)
				select {
				case CanalReady <- struct{}{}:
					// Aviso si estaba vacío
				default:
					// No hago nada si ya estaba con señal pendiente
				}
			}
			muColaReady.Unlock()

			// 🌱 Intentar replanificar (ingresar procesos desde swap o new)
			VerificarAdmisiones()
			return

		} else {

		}

		EnviarIO(datos.Dispositivo, datos.PID, datos.Tiempo, disp)
		// Loguear el motivo del bloqueo
		log.Printf("Proceso PID %d bloqueado por dispositivo %s, especificamente %d", datos.PID, datos.Dispositivo, disp.Puerto)
		LogBloqueoIO(proceso.PID, datos.Dispositivo)
		//ip := datos.CPU
		//puerto, _ := strconv.Atoi(datos.Puerto)
		//EnviarInterrupcionCPU(ip, puerto)
		// Iniciar timer de suspensión

	case "DUMP_MEMORY":
		log.Printf(" Recibida syscall DUMP del PID %d", datos.PID)
		LogSyscall(proceso.PID, "DUMP_MEMORY")
		proceso.PC = datos.PC

		// Ejecutar el "bloqueo" y la solicitud de dump a Memoria
		HandlerSyscallDumpInternal(proceso, datos.CPU, datos.Puerto, datos.PC)

	default: //FALTAN DEMAS INSTRUCCIONES (MAYBE)
		log.Printf("Motivo desconocido recibido desde CPU: %s", datos.Motivo)
	}

	w.WriteHeader(http.StatusOK)
}

func removerPIDDeDispositivo(dispositivo string, pid int) {
	muPIDsPorDispositivoIO.Lock()
	defer muPIDsPorDispositivoIO.Unlock()

	lista := PIDsPorDispositivoIO[dispositivo]
	nuevaLista := []int{}
	for _, p := range lista {
		if p != pid {
			nuevaLista = append(nuevaLista, p)
		}
	}

	if len(nuevaLista) == 0 {
		delete(PIDsPorDispositivoIO, dispositivo)
	} else {
		PIDsPorDispositivoIO[dispositivo] = nuevaLista
	}
}

func estaEnEjecucion(pid int) bool {

	muProcesosEnEjecucion.Lock()
	for _, p := range ProcesosEnEjecucion {
		if p.PID == pid {
			muProcesosEnEjecucion.Unlock()
			return true
		}
	}
	muProcesosEnEjecucion.Unlock()
	return false
}

func reencolarSiCorresponde(p *PCB) {
	muCambiarEstado.Lock()
	if p.EstadoActual != "READY" {
		muCambiarEstado.Unlock()
		log.Printf(" PID %d no está en READY, no se reencola", p.PID)
		return
	}
	muCambiarEstado.Unlock()
	if estaEnEjecucion(p.PID) {
		log.Printf(" PID %d está ejecutando, no se reencola", p.PID)
		return
	}
	// Verificamos si ya está en la ColaReady
	muColaReady.Lock()
	for _, existente := range ColaReady {
		if existente.PID == p.PID {
			log.Printf(" PID %d ya está en ColaReady, no se reencola", p.PID)
			muColaReady.Unlock()
			return
		}
	}

	ColaReady = append(ColaReady, p)
	muColaReady.Unlock()

	select {
	case CanalReady <- struct{}{}:
		log.Printf(" Señal enviada a CanalReady para PID %d", p.PID)
	default:
		log.Printf(" CanalReady ya tenía señal pendiente al reencolar PID %d", p.PID)
	}

}

func removerDeColaPorPID(cola []*PCB, pid int) []*PCB {
	nuevaCola := []*PCB{}
	for _, p := range cola {
		if p.PID != pid {
			nuevaCola = append(nuevaCola, p)
		}
	}
	return nuevaCola
}
func matarProcesosBloqueadosPorIO(dispositivo string) {
	//muPIDsPorDispositivoIO.Lock()
	//defer muPIDsPorDispositivoIO.Unlock()
	fmt.Printf("entre al matar")
	if pids, ok := PIDsPorDispositivoIO[dispositivo]; ok {
		for _, pid := range pids {
			log.Printf("🔴 Dispositivo %s caído: matando PID %d", dispositivo, pid)

			// Sacar de BLOCKED y pasarlo a EXIT
			//Prueba ir a matarProcesos
			muCambiarEstado.Lock()
			if pcb := BuscarPCB(pid); pcb != nil && pcb.EstadoActual == "BLOCKED" || pcb.EstadoActual == "SUSP_BLOCKED" {
				pcb.CambiarEstado("EXIT")
				LogFinProceso(pid)
				//Falta sacarlo de la cola en la que está
				//Tal vez falte sacarlo de la cola
				//Falta cancelar timer de suspension y tal vez lo de canal ready

				metricas := make(map[string]struct{ Count, Time int })
				for estado, count := range pcb.MetricasContador {
					metricas[estado] = struct{ Count, Time int }{
						Count: count,
						Time:  pcb.MetricasTiempo[estado],
					}
				}

				LogMetricasEstado(pcb.PID, metricas)
				NotificarFinProcesoAMemoria(pid)

			}
			muCambiarEstado.Unlock()
		}

		// Limpiar la lista del dispositivo
		delete(PIDsPorDispositivoIO, dispositivo)
	}
}

// BUSCAR EN TODAS LAS COLAS
func BuscarPCB(pid int) *PCB {
	// Buscar en la cola de READY
	muColaReady.Lock()
	for _, pcb := range ColaReady {
		if pcb.PID == pid {
			muColaReady.Unlock()
			return pcb
		}
	}
	muColaReady.Unlock()

	// Buscar en la cola de BLOCKED
	muColaBlocked.Lock()
	for _, pcb := range ColaBlocked {
		if pcb.PID == pid {
			muColaBlocked.Unlock()
			return pcb
		}
	}
	muColaBlocked.Unlock()

	// Buscar en la cola de SUSP_BLOCKED
	muColaSuspBlocked.Lock()
	for _, pcb := range ColaSuspBlocked {
		if pcb.PID == pid {
			muColaSuspBlocked.Unlock()
			return pcb
		}
	}
	muColaSuspBlocked.Unlock()

	// Buscar en la cola de SUSP_READY
	muColaSuspReady.Lock()
	for _, pcb := range ColaSuspReady {
		if pcb.PID == pid {
			muColaSuspReady.Unlock()
			return pcb
		}
	}
	muColaSuspReady.Unlock()

	// Buscar en Procesos en Ejecución
	muProcesosEnEjecucion.Lock()
	for _, pcb := range ProcesosEnEjecucion {
		if pcb.PID == pid {
			muProcesosEnEjecucion.Unlock()
			return pcb
		}
	}
	muProcesosEnEjecucion.Unlock()

	return nil // No se encontró
}

//-----------------------------------------------
//-------------------DUMP_MEMORY-----------------
//-----------------------------------------------

func HandlerSyscallDumpInternal(proceso *PCB, ipCPU string, puertoCPU string, pc int) {
	pid := proceso.PID
	claveCPU := fmt.Sprintf("%s:%s", ipCPU, puertoCPU)

	log.Printf(" [Syscall DUMP] Iniciada para PID=%d", pid)

	// Cambiar a estado BLOCKED mientras espera el dump
	muCambiarEstado.Lock()
	proceso.CambiarEstado("BLOCKED")
	muCambiarEstado.Unlock()

	// Liberar la CPU y devolver tokens
	LiberarCPU(claveCPU)

	// Ahora pedir el dump a Memoria (bloqueante hasta respuesta)
	log.Printf("️ Solicitando dump a Memoria para PID %d", pid)
	ok := SolicitarDumpEnMemoria(pid)
	if !ok {
		// En caso de error → mandar a EXIT
		log.Printf(" Error al hacer dump en Memoria. PID %d va a EXIT", pid)
		muCambiarEstado.Lock()
		proceso.CambiarEstado("EXIT")
		muCambiarEstado.Unlock()

		LogFinProceso(proceso.PID)
		NotificarFinProcesoAMemoria(proceso.PID)
		return
	}

	// Caso OK → avanzar PC para no reejecutar el dump
	proceso.PC++

	// Desbloquear y pasar a READY
	muCambiarEstado.Lock()
	proceso.CambiarEstado("READY")
	muCambiarEstado.Unlock()

	// Encolarlo en READY
	muColaReady.Lock()
	ColaReady = append(ColaReady, proceso)
	muColaReady.Unlock()

	// Notificar planificador corto plazo
	select {
	case CanalReady <- struct{}{}:
	default:
		// Ya había señal pendiente
	}

	log.Printf(" Dump completado. Proceso PID %d vuelto a READY", pid)
}

func SolicitarDumpEnMemoria(pid int) bool {
	url := fmt.Sprintf("http://%s:%d/DUMP_MEMORY", globals.ConfigGlobal.IPMemoria, globals.ConfigGlobal.PuertoMemoria)

	// Armar el body con el PID
	body, _ := json.Marshal(map[string]int{"pid": pid})

	// Hacer el POST
	resp, err := http.Post(url, "application/json", bytes.NewBuffer(body))
	if err != nil {
		log.Printf(" Error al pedir dump a Memoria: %v", err)
		return false
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		log.Printf(" Memoria devolvió error al hacer dump para PID %d", pid)
		return false
	}

	log.Printf(" Dump solicitado exitosamente a Memoria para PID %d", pid)
	return true
}

/*
func HandlerSyscallDump(w http.ResponseWriter, r *http.Request) {
	// Decodificar JSON recibido {"pid": ...}
	var datos struct {
		PID int `json:"pid"`
	}
	if err := json.NewDecoder(r.Body).Decode(&datos); err != nil {
		http.Error(w, "JSON inválido", http.StatusBadRequest)
		return
	}
	pid := datos.PID

	LogSyscall(pid, "DUMP_MEMORY")

	// Buscar el PCB en ejecución
	muProcesosEnEjecucion.Lock()
	var proceso *PCB
	for _, p := range ProcesosEnEjecucion {
		if p.PID == pid {
			proceso = p
			break
		}
	}
	muProcesosEnEjecucion.Unlock()

	if proceso == nil {
		http.Error(w, fmt.Sprintf("PID %d no está en ejecución", pid), http.StatusNotFound)
		log.Printf(" PID %d no encontrado en ejecución para DUMP_MEMORY", pid)
		return
	}

	// Llamar a la lógica interna
	HandlerSyscallDumpInternal(proceso, proceso.IP, strconv.Itoa(proceso.Puerto), proceso.PC)

	// Respuesta HTTP OK
	w.WriteHeader(http.StatusOK)
	fmt.Fprintf(w, "Dump completado exitosamente para PID %d", pid)
}*/

func NotificarFinProcesoAMemoria(pid int) {
	log.Printf(" Notificando fin de PID %d a Memoria", pid)

	url := fmt.Sprintf("http://%s:%d/finalizar", globals.ConfigGlobal.IPMemoria, globals.ConfigGlobal.PuertoMemoria)

	body, _ := json.Marshal(map[string]int{"pid": pid})
	resp, err := http.Post(url, "application/json", bytes.NewBuffer(body))
	if err != nil {
		log.Printf(" Error al notificar fin de proceso a Memoria: %v", err)
		return
	}
	defer resp.Body.Close()
	body, _ = io.ReadAll(resp.Body)
	log.Printf(" Respuesta de memoria al finalizar PID %d: %s", pid, string(body))

	log.Printf("  Se notificó a Memoria la finalización del PID %d", pid)

}

func ManejarInitProc(w http.ResponseWriter, r *http.Request) {
	var datosMap map[string]interface{}
	if err := json.NewDecoder(r.Body).Decode(&datosMap); err != nil {
		http.Error(w, "JSON inválido", http.StatusBadRequest)
		return
	}

	archivo := fmt.Sprintf("%v", datosMap["archivo"])
	tamStr := fmt.Sprintf("%v", datosMap["tamanio"])
	tamanio, err := strconv.Atoi(tamStr)
	if err != nil {
		http.Error(w, "Tamaño inválido", http.StatusBadRequest)
		return
	}

	// Crear el nuevo PCB
	pcb := CrearPCBConDatos(ObtenerSiguientePID(), "NEW", archivo, tamanio)

	// Logs obligatorios
	LogSyscall(pcb.PID, "INIT_PROC")

	// Encolar en NEW y verificar si estaba vacía antes
	muColaNew.Lock()
	estabaVacia := len(ColaNew) == 0
	ColaNew = append(ColaNew, pcb)
	muColaNew.Unlock()

	// Notificar al planificador solo si estaba vacía
	if estabaVacia {
		CanalNew <- struct{}{}
	}

	LogCreacionProceso(pcb.PID)

	w.WriteHeader(http.StatusOK)
}

func manejarDevolucionDeCPU(proceso *PCB) {
	muEstimaciones.Lock()
	defer muEstimaciones.Unlock()
	fmt.Println("Este es el log de la metrica en running ", (proceso.MetricasTiempo["RUNNING"]))
	// Calcular el delta de RUNNING
	tiempoReal := float64(proceso.MetricasTiempo["RUNNING"] - proceso.UltimaRafagaReal)
	proceso.UltimaRafagaReal = proceso.MetricasTiempo["RUNNING"]

	if tiempoReal <= 0 {
		log.Printf("⛔ Tiempo de ráfaga inválido (PID=%d): %.2f", proceso.PID, tiempoReal)
		return
	}

	alpha := globals.ConfigGlobal.Alpha
	nuevaEstimacion := alpha*tiempoReal + (1-alpha)*proceso.EstimadoRafaga
	proceso.EstimadoRafaga = nuevaEstimacion

	log.Printf("📈 PID=%d - T_real=%.2fms → nueva estimación=%.2f (α=%.2f)",
		proceso.PID, tiempoReal, nuevaEstimacion, alpha)
}

// MANEJO DE INTERRUPCIONES
func ManejarInterrupcion(w http.ResponseWriter, r *http.Request) {
	pidStr := r.URL.Query().Get("pid")
	if pidStr == "" {
		http.Error(w, "Falta el parámetro 'pid'", http.StatusBadRequest)
		return
	}

	// Por ahora, nunca interrumpimos nada. Siempre devolvemos false.
	respuesta := map[string]bool{
		"interrumpir": false,
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(respuesta)
}

// -----------------------------------------------------------------------------
// Mediano plazo
// -----------------------------------------------------------------------------

func IoFinalizadoHandler(w http.ResponseWriter, r *http.Request) {

	var data struct {
		PID         int    `json:"pid"`
		Dispositivo string `json:"io"`
		IP          string `json:"ip"`
		Puerto      int    `json:"puerto"`
	}

	if err := json.NewDecoder(r.Body).Decode(&data); err != nil {
		http.Error(w, "Solicitud inválida", http.StatusBadRequest)
		return
	}

	muGlobalsIOSRegistrados.Lock()

	for i := range globals.IOSRegistrados {

		d := &globals.IOSRegistrados[i]
		fmt.Printf("Previo a liberar, nombre: %s, de IP: %s y de puerto %d.", data.Dispositivo, data.IP, data.Puerto)
		fmt.Printf("Previo a liberar, nombre: %s, de IP: %s y de puerto %d.", d.Nombre, d.IP, d.Puerto)
		if d.Nombre == data.Dispositivo && d.IP == data.IP && d.Puerto == data.Puerto {
			fmt.Printf("Se liberó la IO de nombre: %s, de IP: %s y de puerto %d.", data.Dispositivo, d.IP, d.Puerto)
			d.Semaforo <- struct{}{}
			IOsDisponibles <- struct{}{}
			break
		}
	}
	muGlobalsIOSRegistrados.Unlock()
	log.Printf(" Recibido FIN de IO para PID %d", data.PID)

	// 1 Si estaba en BLOCKED → pasa a READY y se cancela su suspensión
	muColaBlocked.Lock()
	for i, p := range ColaBlocked {
		if p.PID == data.PID {

			ColaBlocked = append(ColaBlocked[:i], ColaBlocked[i+1:]...)
			muColaBlocked.Unlock()
			//  Check importante
			muCambiarEstado.Lock()
			if p.EstadoActual == "EXIT" {
				fmt.Printf(" Handler IO: PID %d ya está en EXIT, no se encola a READY.\n", p.PID)
				w.WriteHeader(http.StatusOK)
				muCambiarEstado.Unlock()
				return
			}
			p.CambiarEstado("READY")
			muCambiarEstado.Unlock()
			muColaReady.Lock()
			ColaReady = append(ColaReady, p)
			muColaReady.Unlock()
			LogFinIO(p.PID)

			muPIDsPorDispositivoIO.Lock()
			PIDsPorDispositivoIO[data.Dispositivo] = removerPID(PIDsPorDispositivoIO[data.Dispositivo], p.PID)
			muPIDsPorDispositivoIO.Unlock()

			// Cancelar timer de suspensión si estaba corriendo
			muCancelarSuspension.Lock()
			if p.CancelarSuspension != nil {
				close(p.CancelarSuspension)
				p.CancelarSuspension = nil
			}
			muCancelarSuspension.Unlock()
			select {
			case CanalReady <- struct{}{}:
				// Aviso si estaba vacío
			default:
				// No hago nada si ya estaba con señal pendiente
			}

			w.WriteHeader(http.StatusOK)
			return
		}
	}
	muColaBlocked.Unlock()

	// 2 Si el proceso estaba en SUSP_BLOCKED → pasa a SUSP_READY

	muColaSuspBlocked.Lock()

	for i, p := range ColaSuspBlocked {
		if p.PID == data.PID {

			ColaSuspBlocked = append(ColaSuspBlocked[:i], ColaSuspBlocked[i+1:]...)
			muColaSuspBlocked.Unlock()

			muCambiarEstado.Lock()
			p.CambiarEstado("SUSP_READY")
			muCambiarEstado.Unlock()

			muPIDsPorDispositivoIO.Lock()
			PIDsPorDispositivoIO[data.Dispositivo] = removerPID(PIDsPorDispositivoIO[data.Dispositivo], p.PID)
			muPIDsPorDispositivoIO.Unlock()

			muColaSuspReady.Lock()
			ColaSuspReady = append(ColaSuspReady, p)
			muColaSuspReady.Unlock()

			log.Printf(" PID %d pasó de SUSP.BLOCKED a SUSP.READY", p.PID)

			//  Intentar traerlo a memoria
			//<-CanalPrueba
			VerificarAdmisiones()
			w.WriteHeader(http.StatusOK)
			return
		}
	}
	muColaSuspBlocked.Unlock()

	log.Printf("PID %d no encontrado ni en BLOCKED ni en SUSP_BLOCKED", data.PID)
	w.WriteHeader(http.StatusNotFound)
}

/*
func iniciarTimerSuspension(p *PCB) {
	duracion := time.Duration(globals.ConfigGlobal.SuspensionTime) * time.Millisecond
	timer := time.NewTimer(duracion)

	// Creamos el canal de cancelación si no existe
	muCancelarSuspension.Lock()
	if p.CancelarSuspension == nil {
		p.CancelarSuspension = make(chan struct{})
	}
	cancelar := p.CancelarSuspension
	muCancelarSuspension.Unlock()

	go func() {

		select {
		case <-timer.C:

			muColaBlocked.Lock()

			for i, pcb := range ColaBlocked {
				muCambiarEstado.Lock()
				estado := pcb.EstadoActual
				muCambiarEstado.Unlock()
				if pcb.PID == p.PID {
					fmt.Println(" Encontré el PID en la cola")

					if estado == "BLOCKED" {
						fmt.Println("Está en BLOCKED, entro al if")
					} else {
						fmt.Printf("Pero el estado es: %s\n", estado)
					}
				}
				if pcb.PID == p.PID && estado == "BLOCKED" {
					// Sacar de BLOCKED
					ColaBlocked = append(ColaBlocked[:i], ColaBlocked[i+1:]...)
					muColaBlocked.Unlock()
					muCambiarEstado.Lock()
					pcb.CambiarEstado("SUSP_BLOCKED")
					muCambiarEstado.Unlock()
					muColaSuspBlocked.Lock()
					ColaSuspBlocked = append(ColaSuspBlocked, pcb)
					muColaSuspBlocked.Unlock()
					select {
					case CanalNew <- struct{}{}:
					default:
					}
					log.Printf(" PID %d suspendido por timeout. Estado: SUSP.BLOCKED\n", pcb.PID)
					log.Printf(" PID %d pasó a SUSP. BLOCKED\n", pcb.PID)

					// Mover a swap

					NotificarSuspensionAMemoria(pcb) //PROBAR SI TAMBIEN ES NECESARIO SACAR GO

					VerificarAdmisiones()
					//VerificarAdmisiones()
					return
				}
			}

			muColaBlocked.Unlock()

		case <-cancelar:
			// El IO terminó antes → no suspender
			log.Printf(" Timer de suspensión cancelado para PID %d", p.PID)
			timer.Stop()
			return
		}
	}()
}*/

func iniciarTimerSuspension(p *PCB) {
	duracion := time.Duration(globals.ConfigGlobal.SuspensionTime) * time.Millisecond
	timer := time.NewTimer(duracion)

	muCancelarSuspension.Lock()
	if p.CancelarSuspension == nil {
		p.CancelarSuspension = make(chan struct{})
	}
	cancelar := p.CancelarSuspension
	muCancelarSuspension.Unlock()

	go func() {
		select {
		case <-timer.C:
			muCambiarEstado.Lock()
			if p.EstadoActual == "BLOCKED" {
				p.CambiarEstado("SUSP_BLOCKED")
				muCambiarEstado.Unlock()
				NotificarSuspensionAMemoria(p)
				// Despertar planificador
				select {
				case CanalNew <- struct{}{}:
				default:
				}
				muColaBlocked.Lock()
				ColaBlocked = removerDeColaPorPID(ColaBlocked, p.PID)
				muColaBlocked.Unlock()

				muColaSuspBlocked.Lock()
				ColaSuspBlocked = append(ColaSuspBlocked, p)
				muColaSuspBlocked.Unlock()

				log.Printf(" PID %d suspendido por timeout. Estado: SUSP_BLOCKED", p.PID)

				// Swap

			} else {
				muCambiarEstado.Unlock()
				log.Printf(" Timer de suspensión vencido pero PID %d ya no estaba en BLOCKED", p.PID)
			}
		case <-cancelar:
			log.Printf(" Timer de suspensión cancelado para PID %d", p.PID)
			timer.Stop()
		}
	}()
}

func NotificarSuspensionAMemoria(p *PCB) {
	url := fmt.Sprintf("http://%s:%d/suspender", globals.ConfigGlobal.IPMemoria, globals.ConfigGlobal.PuertoMemoria)
	body, _ := json.Marshal(map[string]int{"pid": p.PID})
	resp, err := http.Post(url, "application/json", bytes.NewBuffer(body))
	if err != nil {
		log.Printf(" Error al notificar suspensión a Memoria: %v", err)
		return
	}
	defer resp.Body.Close()
	CanalPrueba <- struct{}{}
	log.Printf(" Se notificó a Memoria la suspensión del PID %d", p.PID)

}

func VerificarAdmisiones() {
	// 🔁 Intentar vaciar SUSP.READY mientras se pueda
	for {
		muColaSuspReady.Lock()
		if len(ColaSuspReady) == 0 || !HayMemoriaDisponible(ColaSuspReady[0].Tamanio) {
			muColaSuspReady.Unlock()
			break
		}
		fmt.Println("El tamaño del elemento más viejo de la ColaSuspReady es de: ", ColaSuspReady[0].Tamanio)
		p := ColaSuspReady[0]
		ColaSuspReady = ColaSuspReady[1:]
		muColaSuspReady.Unlock()

		muCambiarEstado.Lock()
		estado := p.EstadoActual
		muCambiarEstado.Unlock()
		if estado != "EXIT" {
			if TraerDeSwapAMemoria(p) {
				muCambiarEstado.Lock()
				p.CambiarEstado("READY")
				muCambiarEstado.Unlock()
				reencolarSiCorresponde(p)
				log.Printf(" Proceso PID %d volvió a memoria (de SUSP.READY)", p.PID)
			}
		}
	}

	// Intentar ingresar NEW mientras haya memoria
	for {
		muColaSuspReady.Lock()
		haySuspReady := len(ColaSuspReady) > 0
		muColaSuspReady.Unlock()
		if haySuspReady {
			log.Println(" Todavía hay procesos en SUSP.READY, no se admite desde NEW")
			break
		}

		muColaNew.Lock()

		if len(ColaNew) == 0 {
			muColaNew.Unlock()
			break
		}
		muColaNew.Unlock()
		alg := globals.ConfigGlobal.ReadyIngressAlgorithm
		var puedeAdmitirse bool

		if alg == "FIFO" {
			// Se intenta con el primero
			muColaNew.Lock()
			puedeAdmitirse = HayMemoriaDisponible(ColaNew[0].Tamanio)
			muColaNew.Unlock()
		} else if alg == "PMCP" {
			// Buscar el proceso más chico
			muColaNew.Lock()
			menor := seleccionarPMCP(ColaNew)
			muColaNew.Unlock()
			if menor != nil {
				puedeAdmitirse = HayMemoriaDisponible(menor.Tamanio)
			} else {
				puedeAdmitirse = false
			}
		}
		muColaNew.Lock()
		if !puedeAdmitirse {
			muColaNew.Unlock()
			break
		}
		muColaNew.Unlock()

		select {
		case CanalNew <- struct{}{}:
			log.Printf(" Señal enviada a CanalNew para admitir desde NEW (%s)", alg)
		default:
			log.Println(" CanalNew ya tenía señal pendiente")
		}
	}

}

func HayMemoriaDisponible(tamanio int) bool {
	url := fmt.Sprintf("http://%s:%d/puedo_almacenar", globals.ConfigGlobal.IPMemoria, globals.ConfigGlobal.PuertoMemoria)

	payload := map[string]int{"tamanio": tamanio}
	data, _ := json.Marshal(payload)

	resp, err := http.Post(url, "application/json", bytes.NewBuffer(data))
	if err != nil {
		log.Printf(" Error al consultar disponibilidad de memoria: %v", err)
		return false
	}
	defer resp.Body.Close()

	var resultado struct {
		Disponible bool `json:"disponible"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&resultado); err != nil {
		log.Printf(" Error al decodificar respuesta de Memoria: %v", err)
		return false
	}

	log.Printf(" Memoria disponible para %d bytes: %v", tamanio, resultado.Disponible)
	return resultado.Disponible
}

func TraerDeSwapAMemoria(p *PCB) bool {
	url := fmt.Sprintf("http://%s:%d/restaurar", globals.ConfigGlobal.IPMemoria, globals.ConfigGlobal.PuertoMemoria)
	body, _ := json.Marshal(map[string]int{"pid": p.PID})
	resp, err := http.Post(url, "application/json", bytes.NewBuffer(body))
	if err != nil {
		log.Printf("Error al traer proceso PID %d de SWAP: %v", p.PID, err)
		return false
	}
	defer resp.Body.Close()

	return resp.StatusCode == http.StatusOK
}
