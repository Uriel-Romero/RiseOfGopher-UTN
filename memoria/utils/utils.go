package utils

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"log/slog"
	"math"
	"net/http"
	"os"
	"sort"
	"strings"
	"sync"
	"time"
)

// =============================
// VARIABLES GLOBALES
// =============================

var config Config
var InstruccionesPorProceso = make(map[int][]string)
var EspacioUsuario []byte
var processMemoryMap = make(map[int]*ProcesoMemoria)

// =============================
// SEMAFOROS MUTEX
// =============================

var muProcessMemoryMap sync.Mutex
var muEspacioUsuario sync.Mutex
var muInstruccionesPorProceso sync.Mutex
var muProteccionFileSWAP sync.Mutex //Prueba proteger el FileSwap

// =============================
// ESTRUCTURAS
// =============================

type Config struct {
	PortMemory     int    `json:"puerto_memoria"`
	IPMemory       string `json:"ip_memoria"`
	TamanioMemoria int    `json:"tamanio_de_memoria"`
	PageSize       int    `json:"page_size"`
	EntriesPerPage int    `json:"entries_per_page"`
	NumberOfLevels int    `json:"number_of_levels"`
	MemoryDelay    int    `json:"memory_delay"`
	SwapfilePath   string `json:"swapfile_path"`
	SwapDelay      int    `json:"swap_delay"`
	LogLevel       string `json:"log_level"`
	DumpPath       string `json:"dump_path"`
	ScriptsPath    string `json:"scripts_path"`
	IPKernel       string `json:"ip_kernel"`
	PuertoKernel   int    `json:"puerto_kernel"`
	Algoritmo      string `json:"Algoritmo"`
}
type EntradaPagina struct {
	Frame    int
	Presente bool
}

// Tabla de paginas con niveles
type TablaDePaginas struct {
	Nivel     int
	Entradas  map[int]*EntradaPagina  // índice -> entrada
	SubTablas map[int]*TablaDePaginas // para niveles intermedios
}

// Para métricas por proceso
type Metricas struct {
	AccesosTP     int
	Instrucciones int
	SwapIn        int
	SwapOut       int
	Lecturas      int
	Escrituras    int
}

// ProcesoParaMemoria es la estructura recibida por /init
type ProcesoParaMemoria struct {
	PID     int    `json:"pid"`
	Tamanio int    `json:"tamanio"`
	Archivo string `json:"archivo"`
}
type ProcesoMemoria struct {
	PID           int
	TablasPaginas *TablaDePaginas
	SwapMap       map[int]int
	Metricas      Metricas
	Estado        string
	Tamanio       int //Prueba para restaurar bien del suspendido
}

// Estructura para manejar solicitudes de lectura de memoria
type LecturaMemoria struct {
	Direccion int `json:"direccion_fisica"` //FISICA
	PID       int `json:"pid"`
	Tamanio   int `json:"tamanio"`
}

// Estructura para manejar solicitudes de escritura de memoria
type EscrituraMemoria struct {
	PID       int    `json:"pid"`
	Direccion int    `json:"direccion_fisica"` // FÍSICA
	Tamanio   int    `json:"tamanio"`
	Contenido string `json:"contenido"`
}

// FetchRequest representa una solicitud de instrucción
type FetchRequest struct {
	PID int `json:"pid"`
	PC  int `json:"pc"`
}

// =============================
// HANDLERS HTTP
// =============================

// Handler para /init
func HandlerInit(w http.ResponseWriter, r *http.Request) {
	type Request struct {
		PID     int    `json:"pid"`
		Tamano  int    `json:"tamanio"` // campo que el Kernel debe enviar
		Archivo string `json:"archivo"` // ruta al archivo que Memoria debe leer
	}
	fmt.Printf("--------------llego algo---------------------------")
	// Leer el body para debug (opcional)
	body, _ := io.ReadAll(r.Body)
	log.Println("Body recibido en /init:", string(body))
	r.Body = io.NopCloser(bytes.NewBuffer(body)) // para poder volver a leerlo

	var req Request
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "JSON inválido", http.StatusBadRequest)
		log.Printf("Error al parsear JSON: %v", err)
		return
	}
	log.Printf("[INIT DEBUG] Recibido PID=%d, Tamaño=%d, Archivo=%s", req.PID, req.Tamano, req.Archivo)

	// Verificar si el PID ya fue inicializado
	muProcessMemoryMap.Lock()
	if _, existe := processMemoryMap[req.PID]; existe {
		http.Error(w, fmt.Sprintf("PID %d ya existe", req.PID), http.StatusBadRequest)
		Logger.Warn("Intento de inicializar PID duplicado", slog.Int("PID", req.PID))
		return
	}
	muProcessMemoryMap.Unlock()

	//  LOG #2: Estado actual de memoria
	log.Printf("[INIT DEBUG] Tamaño de página: %d", config.PageSize)
	log.Printf("🔧 Proceso recibido - PID: %d, Tamaño: %d, Archivo: %s", req.PID, req.Tamano, req.Archivo)
	Logger.Info(fmt.Sprintf("## PID: %d - Proceso Creado - Tamaño: %d", req.PID, req.Tamano))

	// Leer el archivo de instrucciones
	datos, err := os.ReadFile(req.Archivo)
	if err != nil {
		http.Error(w, "Error al leer el archivo", http.StatusInternalServerError)
		log.Printf("No se pudo leer el archivo: %v", err)
		return
	}

	instrucciones := strings.Split(string(datos), "\n")
	muInstruccionesPorProceso.Lock()
	InstruccionesPorProceso[req.PID] = instrucciones
	muInstruccionesPorProceso.Unlock()
	log.Printf("Instrucciones cargadas para PID %d: %v", req.PID, instrucciones)

	paginasNecesarias := int(math.Ceil(float64(req.Tamano) / float64(config.PageSize))) //Puede ser importante para busqueda problema pedir memoria
	// Primero creás la entrada vacía
	nuevoProceso := &ProcesoMemoria{
		PID:      req.PID,
		SwapMap:  make(map[int]int),
		Metricas: Metricas{},
		Estado:   "activo",
		Tamanio:  req.Tamano,
	}
	muProcessMemoryMap.Lock()
	processMemoryMap[req.PID] = nuevoProceso
	muProcessMemoryMap.Unlock()

	framesDisponibles := contarFramesLibres()                                                                          //Prueba
	fmt.Printf("En 1 iniciar %d, AHORA HAY %d de memoria disponible ", req.PID, (framesDisponibles * config.PageSize)) //Prueba

	tabla := crearTablasParaProceso(nuevoProceso, paginasNecesarias)                                                   //Puede ser importante para busqueda problema pedir memoria
	nuevoProceso.TablasPaginas = tabla                                                                                 //Puede ser importante para busqueda problema pedir memoria
	fmt.Printf("La tabla en iniciar es: %+v\n", tabla)                                                                 //Prueba
	framesDisponibles = contarFramesLibres()                                                                           //Prueba
	fmt.Printf("En 2 iniciar %d, AHORA HAY %d de memoria disponible ", req.PID, (framesDisponibles * config.PageSize)) //Prueba

	// Confirmación al Kernel
	w.Header().Set("Content-Type", "application/json")
	// ⚠️ En entrega final, cambiar esta respuesta por: w.Write([]byte("OK"))
	w.Write([]byte("OK"))

	// Log dinámico de frames ocupados
	var framesOcupados []int
	ocupados := make(map[int]bool)
	muProcessMemoryMap.Lock()
	for _, proceso := range processMemoryMap {
		if proceso.TablasPaginas == nil {
			continue
		}
		frames := recolectarFrames(proceso.TablasPaginas) // REVISAR ESTA FUNCIÓN LUEGO
		for _, f := range frames {
			if !ocupados[f] {
				framesOcupados = append(framesOcupados, f)
				ocupados[f] = true
			}
		}
	}
	muProcessMemoryMap.Unlock()
	sort.Ints(framesOcupados)
	log.Printf("[INIT DEBUG] Frames ocupados actualmente: %v", framesOcupados)
	//PRUEBA
	fmt.Printf("La tabla luego de iniciar es: %+v\n", tabla)
	framesDisponibles = contarFramesLibres()                                                                                   //Prueba
	fmt.Printf("Luego de que iniciar %d, AHORA HAY %d de memoria disponible ", req.PID, (framesDisponibles * config.PageSize)) //Prueba

}

// Handler para /handshake
func HandlerHandshake(respuesta http.ResponseWriter, solicitud *http.Request) {
	fmt.Fprintln(respuesta, "Hola, soy la Memoria")
	log.Println(" Handshake realizado con otro módulo")
}

// Handler para /lectura
func HandlerLectura(w http.ResponseWriter, r *http.Request) {
	var pedido LecturaMemoria
	if err := json.NewDecoder(r.Body).Decode(&pedido); err != nil {
		http.Error(w, "Error al decodificar el JSON", http.StatusBadRequest)
		return
	}
	if pedido.Tamanio <= 0 {
		http.Error(w, "Tamaño inválido", http.StatusBadRequest)
		return
	}
	if pedido.Direccion < 0 || pedido.Direccion+pedido.Tamanio > len(EspacioUsuario) {
		http.Error(w, "Dirección fuera de rango", http.StatusBadRequest)
		return
	}
	muEspacioUsuario.Lock()
	valores := make([]byte, pedido.Tamanio)
	copy(valores, EspacioUsuario[pedido.Direccion:pedido.Direccion+pedido.Tamanio])
	muEspacioUsuario.Unlock()

	// Métricas
	muProcessMemoryMap.Lock()
	if p, ok := processMemoryMap[pedido.PID]; ok {
		p.Metricas.Lecturas++
	}
	muProcessMemoryMap.Unlock()

	time.Sleep(time.Duration(config.MemoryDelay) * time.Millisecond)

	Logger.Info(fmt.Sprintf("## PID: %d - Lectura - Dir. Física: %d - Tamaño: %d", pedido.PID, pedido.Direccion, pedido.Tamanio))

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"direccion_fisica": pedido.Direccion,
		"valor":            string(valores),
	})

}

// Handler para /escritura
func HandlerEscritura(w http.ResponseWriter, r *http.Request) {
	var req EscrituraMemoria

	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "Formato inválido", http.StatusBadRequest)
		return
	}

	if req.Direccion < 0 || req.Direccion+req.Tamanio > len(EspacioUsuario) {
		http.Error(w, "Overflow de memoria", http.StatusBadRequest)
		return
	}

	contenido := make([]byte, req.Tamanio)
	copy(contenido, []byte(req.Contenido))

	muEspacioUsuario.Lock()
	copy(EspacioUsuario[req.Direccion:req.Direccion+req.Tamanio], contenido)
	muEspacioUsuario.Unlock()

	muProcessMemoryMap.Lock()
	if p, ok := processMemoryMap[req.PID]; ok {
		p.Metricas.Escrituras++
	}
	muProcessMemoryMap.Unlock()

	time.Sleep(time.Duration(config.MemoryDelay) * time.Millisecond)

	Logger.Info(fmt.Sprintf("## PID: %d - Escritura - Dir. Física: %d - Tamaño: %d", req.PID, req.Direccion, req.Tamanio))

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]string{
		"resultado": "OK",
	})
}

// Handler para /fetch devuelve una instrucción según PID y PC
func HandlerFetch(w http.ResponseWriter, r *http.Request) {
	var req struct {
		PID int `json:"pid"`
		PC  int `json:"pc"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "JSON inválido", http.StatusBadRequest)
		return
	}
	muInstruccionesPorProceso.Lock()
	instrucciones, existe := InstruccionesPorProceso[req.PID]
	muInstruccionesPorProceso.Unlock()
	if !existe || req.PC < 0 || req.PC >= len(instrucciones) {
		http.Error(w, "Instrucción no encontrada", http.StatusNotFound)
		return
	}

	instruccion := instrucciones[req.PC]
	Logger.Info(fmt.Sprintf("## PID: %d - Obtener instrucción: %d - Instrucción: %s", req.PID, req.PC, instruccion))
	muProcessMemoryMap.Lock()
	if p, ok := processMemoryMap[req.PID]; ok {
		p.Metricas.Instrucciones++
	}
	muProcessMemoryMap.Unlock()
	time.Sleep(time.Duration(config.MemoryDelay) * time.Millisecond)

	// Respuesta clara y estándar
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]string{
		"instruccion": instruccion, // ⚠️ este campo debe coincidir con el struct del CPU
	})
}

// Handler para /finalizar
func HandlerFinalizar(w http.ResponseWriter, r *http.Request) {
	type Request struct {
		PID int `json:"pid"`
	}
	var req Request
	err := json.NewDecoder(r.Body).Decode(&req)
	if err != nil {
		http.Error(w, "Error al decodificar JSON", http.StatusBadRequest)
		return
	}

	// Validar existencia
	muProcessMemoryMap.Lock()
	if _, existe := processMemoryMap[req.PID]; !existe {
		muProcessMemoryMap.Unlock()
		http.Error(w, fmt.Sprintf("PID %d ya fue finalizado o no existe", req.PID), http.StatusBadRequest)
		Logger.Warn("Intento de finalizar un PID inexistente", slog.Int("PID", req.PID))
		return
	}

	// Loguear métricas y eliminar entrada de memoria
	if p, ok := processMemoryMap[req.PID]; ok {
		m := p.Metricas
		Logger.Info(fmt.Sprintf("## PID: %d - Proceso Destruido - Métricas - Acc.T.Pag: %d; Inst.Sol.: %d; SWAP: %d; Mem.Prin.: %d; Lec.Mem.: %d; Esc.Mem.: %d",
			req.PID,
			m.AccesosTP,
			m.Instrucciones,
			m.SwapOut,
			m.SwapIn,
			m.Lecturas,
			m.Escrituras,
		))
		//processMemoryMap[req.PID].TablasPaginas = nil //PRUEBA agregar esto
		//ACA PROBAMOS----------------
		LiberarMemoriaDeProceso(req.PID)

		processMemoryMap[req.PID].TablasPaginas = nil

		delete(processMemoryMap, req.PID)

	} else {
		Logger.Warn("Proceso finalizado sin métricas registradas", slog.Int("PID", req.PID))
	}
	muProcessMemoryMap.Unlock()
	// Confirmación
	// PRUEBA
	framesDisponibles := contarFramesLibres()                                                                                //Prueba
	fmt.Printf("Luego de que muera %d, AHORA HAY %d de memoria disponible ", req.PID, (framesDisponibles * config.PageSize)) //Prueba
	w.Write([]byte("OK"))
}

// Función de prueba para liberar el espacio de un proceso en cuanto muere
func LiberarMemoriaDeProceso(pid int) {
	//muProcessMemoryMap.Lock()
	//defer muProcessMemoryMap.Unlock()

	proceso, ok := processMemoryMap[pid]
	if !ok || proceso.TablasPaginas == nil {
		fmt.Printf("[DEBUG] No existe proceso %d en processMemoryMap\n", pid)
		return // Nada para liberar
	}
	if proceso.TablasPaginas == nil {
		fmt.Printf("[DEBUG] TablasPaginas es nil para PID %d\n", pid)
		return
	}

	pageSize := config.PageSize
	frames := recolectarFrames(proceso.TablasPaginas)
	fmt.Printf("[DEBUG] Frames a liberar de PID %d: %v\n", pid, frames)

	if len(frames) == 0 {
		fmt.Printf("[DEBUG] NO HAY FRAMES para liberar de PID %d (recolectarFrames devolvió vacío)\n", pid)
	}

	muEspacioUsuario.Lock()
	for _, frame := range frames {
		inicio := frame * pageSize
		fin := inicio + pageSize
		fmt.Printf("[DEBUG] Limpiando bytes en frame %d (bytes %d a %d)\n", frame, inicio, fin)
		copy(EspacioUsuario[inicio:fin], make([]byte, pageSize)) // Limpieza real //Pruebo comentandolo
		//listaDeBytesVacios:=make([]byte, pageSize)
		//EspacioUsuario[inicio:fin]=listaDeBytesVacios
	}
	/* PRUEBA
	   for _, entrada := range proceso.TablasPaginas.Entradas {
	       if entrada != nil && entrada.Presente {
	           entrada.Presente = false
	       }
	   }
	   Fin prueba*/
	/* //Lo que usamos de referenica
	   for _, proc := range processMemoryMap {
	        frames := recolectarFrames(proc.TablasPaginas)
	        for _, f := range frames {
	            ocupados[f] = true
	        }
	    }
	*/
	framesBorrados := borrarFrames(proceso.TablasPaginas)
	//Comprobar si funcionó
	frames = recolectarFrames(proceso.TablasPaginas)
	fmt.Printf("[DEBUG] Frames a liberar de PID %d: %v\n", pid, frames)

	if len(frames) == 0 {
		fmt.Printf("Ya no hay frames para liberar de este PID %d (recolectarFrames devolvió vacío)\n", pid)
		fmt.Printf("Los frames borrados de PID %d fueron %v\n", pid, framesBorrados)
	}
	muEspacioUsuario.Unlock()
}

// //////////////////////////////////////////////////////////
// Borra todos los marcos usados por una tabla
func borrarFrames(tabla *TablaDePaginas) []int {
	var frames []int
	vistos := make(map[int]bool)

	var borrar func(*TablaDePaginas)
	borrar = func(tabla *TablaDePaginas) {
		if tabla == nil {
			return
		}

		for contador, entrada := range tabla.Entradas {
			if entrada != nil && entrada.Presente {
				if !vistos[entrada.Frame] {
					frames = append(frames, entrada.Frame)
					vistos[entrada.Frame] = true
					tabla.Entradas[contador] = nil
				}
			}
		}

		for _, sub := range tabla.SubTablas {
			borrar(sub)
		}
	}

	borrar(tabla)
	return frames
}

// Handler para /suspender
func HandlerSuspender(w http.ResponseWriter, r *http.Request) {
	var req struct{ PID int }
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "JSON inválido", http.StatusBadRequest)
		return
	}

	err := SuspenderProceso(req.PID)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Write([]byte("OK"))
}

// Handler para /restaurar
func HandlerRestaurar(w http.ResponseWriter, r *http.Request) {
	var req struct {
		PID int `json:"pid"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "JSON inválido", http.StatusBadRequest)
		return
	}
	fmt.Printf("Por el proceso %d, llamé a handler restaurar", req.PID) //Prueba

	err := RestaurarProceso(req.PID)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	// PRUEBA PARA VER TEMA DE FRAMES OCUPADOS
	framesDisponibles := contarFramesLibres()                                                                                 //Prueba
	fmt.Printf("Luego de que vuelva %d, AHORA HAY %d de memoria disponible ", req.PID, (framesDisponibles * config.PageSize)) //Prueba
	w.Write([]byte("OK"))
}

// Handler para /dump
func HandlerDumpProceso(w http.ResponseWriter, r *http.Request) {
	var req struct {
		PID int `json:"pid"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "JSON inválido", http.StatusBadRequest)
		return
	}
	muProcessMemoryMap.Lock()
	if _, ok := processMemoryMap[req.PID]; !ok {
		muProcessMemoryMap.Unlock()
		http.Error(w, fmt.Sprintf("PID %d no existe en memoria", req.PID), http.StatusNotFound)
		return
	}
	muProcessMemoryMap.Unlock()

	err := GenerarMemoryDumpDeProceso(req.PID)
	if err != nil {
		http.Error(w, fmt.Sprintf("Error al generar dump: %v", err), http.StatusInternalServerError)
		return
	}

	time.Sleep(time.Duration(config.MemoryDelay) * time.Millisecond)

	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(map[string]string{
		"resultado": fmt.Sprintf("Dump de PID %d generado correctamente", req.PID),
	})
}

// Handler para /traducir recibe un pid y número de página, y devuelve el marco correspondiente
func HandlerTraducir(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Método no permitido", http.StatusMethodNotAllowed)
		return
	}

	var req struct {
		PID    int `json:"pid"`
		Pagina int `json:"pagina"`
	}

	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "JSON inválido", http.StatusBadRequest)
		return
	}

	// Convertimos la página a dirección lógica
	pageSize := config.PageSize
	direccionLogica := req.Pagina * pageSize

	// Usamos la función real de traducción
	direccionFisica, err := TraducirDireccionLogica(req.PID, direccionLogica)
	if err != nil {
		http.Error(w, fmt.Sprintf("Error al traducir: %v", err), http.StatusInternalServerError)
		return
	}

	// Devolvemos solo el marco (no el offset)
	marco := direccionFisica / pageSize

	resp := map[string]int{"marco": marco}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(resp)
}

// Handler para /pagina_completa sirve para cuando hay cache MISS y CPU pide a memoria contenido de una pagina
func HandlerObtenerPaginaCompleta(w http.ResponseWriter, r *http.Request) {
	var req struct {
		PID             int `json:"pid"`
		DireccionFisica int `json:"direccion_fisica"`
	}

	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "Formato inválido", http.StatusBadRequest)
		return
	}
	muProcessMemoryMap.Lock()
	if _, ok := processMemoryMap[req.PID]; !ok {
		muProcessMemoryMap.Unlock()
		http.Error(w, "PID inexistente", http.StatusNotFound)
		return
	}
	muProcessMemoryMap.Unlock()

	pageSize := config.PageSize
	offset := req.DireccionFisica

	// Validar que sea el comienzo de una página
	if offset%pageSize != 0 {
		http.Error(w, "La dirección no es el inicio de una página", http.StatusBadRequest)
		return
	}

	if offset < 0 || offset+pageSize > len(EspacioUsuario) {
		http.Error(w, "Dirección fuera de rango", http.StatusBadRequest)
		return
	}
	muEspacioUsuario.Lock()
	contenido := EspacioUsuario[offset : offset+pageSize]
	muEspacioUsuario.Unlock()
	muProcessMemoryMap.Lock()
	if p, ok := processMemoryMap[req.PID]; ok {
		p.Metricas.Lecturas++
	}
	muProcessMemoryMap.Unlock()
	Logger.Info(fmt.Sprintf("## PID: %d - Lectura - Dir. Física: %d - Tamaño: %d", req.PID, offset, pageSize))

	time.Sleep(time.Duration(config.MemoryDelay) * time.Millisecond)

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]string{
		"contenido": string(contenido),
	})
}

// Handler para puedo_almacenar sirve para ver si puedo pasar un proceso de NEW  a READY
func HandlerPuedoAlmacenar(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Tamanio int `json:"tamanio"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]bool{"disponible": false})
		return
	}

	if req.Tamanio < 0 {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]bool{"disponible": false})
		return
	}

	// Calcular necesidad
	paginasNecesarias := int(math.Ceil(float64(req.Tamanio) / float64(config.PageSize)))
	framesDisponibles := contarFramesLibres()
	disponible := paginasNecesarias <= framesDisponibles
	fmt.Printf("Se pidió un tamaño de %d y se tenía un tamaño de %d \n", req.Tamanio, (framesDisponibles * config.PageSize)) //Prueba
	log.Printf(" /puedo_almacenar => %d páginas pedidas, %d frames libres, resultado: %v",
		paginasNecesarias, framesDisponibles, disponible)

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]bool{"disponible": disponible})
}

// Handler para actualizar_pagina sirve para copiar el contenido de una pagina modificada y reemplazada en cache
func HandlerActualizarPaginaCompleta(w http.ResponseWriter, r *http.Request) {
	var req struct {
		PID             int    `json:"pid"`
		DireccionFisica int    `json:"direccion_fisica"`
		Contenido       string `json:"contenido"` // debe tener longitud = PageSize
	}

	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "Formato inválido", http.StatusBadRequest)
		return
	}
	muProcessMemoryMap.Lock()
	proceso, ok := processMemoryMap[req.PID]
	muProcessMemoryMap.Unlock()
	if !ok {
		http.Error(w, "PID inexistente", http.StatusNotFound)
		return
	}

	pageSize := config.PageSize
	offset := req.DireccionFisica

	// Validar que la dirección sea el inicio de una página
	if offset%pageSize != 0 {
		http.Error(w, "La dirección no es el inicio de una página", http.StatusBadRequest)
		return
	}

	// Validar límites
	if offset < 0 || offset+pageSize > len(EspacioUsuario) {
		http.Error(w, "Dirección fuera de rango", http.StatusBadRequest)
		return
	}

	// Validar tamaño del contenido
	if len(req.Contenido) != pageSize {
		http.Error(w, fmt.Sprintf("Contenido inválido. Se esperaban %d bytes", pageSize), http.StatusBadRequest)
		return
	}

	// Simular retardo de acceso a memoria
	time.Sleep(time.Duration(config.MemoryDelay) * time.Millisecond)

	// Escribir el contenido en memoria
	muEspacioUsuario.Lock()
	copy(EspacioUsuario[offset:offset+pageSize], []byte(req.Contenido))
	muEspacioUsuario.Unlock()

	// Registrar métrica

	muProcessMemoryMap.Lock()
	proceso.Metricas.Escrituras++
	muProcessMemoryMap.Unlock()
	Logger.Info(fmt.Sprintf("## PID: %d - Escritura - Dir. Física: %d - Tamaño: %d", req.PID, offset, pageSize))

	w.WriteHeader(http.StatusOK)
}

// =============================
// FUNCIONES INTERNAS
// =============================

//CARGA Y ACCESO A CONFIG

// CargarConfig lee el archivo de configuración
func CargarConfig(ruta string) error {
	data, err := os.ReadFile(ruta)
	if err != nil {
		return fmt.Errorf("error al leer el archivo de configuración: %v", err)
	}
	err = json.Unmarshal(data, &config)
	if err != nil {
		return fmt.Errorf("error al decodificar el JSON: %v", err)
	}
	log.Printf("Configuración cargada: %+v\n", config)
	return nil
}

// Devuelve la configuracion cargada
func GetConfig() Config {
	return config
}

//FUNCIONES  DE ADMINISTRACION DE ESTRUCTURAS

// Crea tablas de páginas de varios niveles OJO ACA!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!
func crearTablasParaProceso(proceso *ProcesoMemoria, cantPaginas int) *TablaDePaginas {
	niveles := config.NumberOfLevels
	root := &TablaDePaginas{Nivel: 1, Entradas: map[int]*EntradaPagina{}, SubTablas: map[int]*TablaDePaginas{}}

	proceso.TablasPaginas = root // Asignamos el root desde el comienzo

	for i := 0; i < cantPaginas; i++ {
		numPagina := i
		indices := make([]int, niveles)
		for j := 0; j < niveles; j++ {
			potencia := intPow(config.EntriesPerPage, niveles-j-1)
			indices[j] = (numPagina / potencia) % config.EntriesPerPage
		}

		actual := root
		for j := 0; j < niveles-1; j++ {
			if actual.SubTablas[indices[j]] == nil {
				actual.SubTablas[indices[j]] = &TablaDePaginas{
					Nivel:     actual.Nivel + 1,
					Entradas:  map[int]*EntradaPagina{},
					SubTablas: map[int]*TablaDePaginas{},
				}
			}
			actual = actual.SubTablas[indices[j]]
		}

		// Ahora que processMemoryMap ya tiene TablasPaginas, buscarFrameLibre verá lo nuevo
		frame := buscarFrameLibre()
		actual.Entradas[indices[niveles-1]] = &EntradaPagina{
			Frame:    frame,
			Presente: true,
		}
	}

	return root
}

// Busca un frame libre en memoria
func buscarFrameLibre() int {
	muProcessMemoryMap.Lock()
	defer muProcessMemoryMap.Unlock()
	pageSize := config.PageSize
	totalFrames := config.TamanioMemoria / pageSize

	usados := make(map[int]bool)
	for _, proc := range processMemoryMap {
		for _, f := range recolectarFrames(proc.TablasPaginas) {
			usados[f] = true
		}
	}

	for i := 0; i < totalFrames; i++ {
		if !usados[i] {
			return i
		}
	}

	panic("No hay marcos libres")
}

// Calcula cuántos frames estan disponibles
func contarFramesLibres() int {
	muProcessMemoryMap.Lock()
	defer muProcessMemoryMap.Unlock()
	total := config.TamanioMemoria / config.PageSize
	ocupados := make(map[int]bool)

	for _, proc := range processMemoryMap {
		frames := recolectarFrames(proc.TablasPaginas)
		for _, f := range frames {
			ocupados[f] = true
		}
	}

	return total - len(ocupados)
}

// Devuelve todos los marcos usados por una tabla
func recolectarFrames(tabla *TablaDePaginas) []int {
	var frames []int
	vistos := make(map[int]bool)

	var recolectar func(*TablaDePaginas)
	recolectar = func(tabla *TablaDePaginas) {
		if tabla == nil {
			return
		}

		for _, entrada := range tabla.Entradas {
			if entrada != nil && entrada.Presente {
				if !vistos[entrada.Frame] {
					frames = append(frames, entrada.Frame)
					vistos[entrada.Frame] = true
				}
			}
		}

		for _, sub := range tabla.SubTablas {
			recolectar(sub)
		}
	}

	recolectar(tabla)
	return frames
}

// Versión vieja
// Devuelve un mapa de nro de página => frame asignado

//-----------------todo lo demas------------------

func obtenerMapaPaginaAFrame1(tabla *TablaDePaginas) map[int]int {
	resultado := make(map[int]int)

	var recorrer func(t *TablaDePaginas, nivelActual int, nroPaginaBase int)
	recorrer = func(t *TablaDePaginas, nivelActual int, nroPaginaBase int) {
		if t == nil {
			return
		}

		for i, entrada := range t.Entradas {
			if t.Nivel == config.NumberOfLevels { // último nivel = páginas reales
				if entrada != nil && entrada.Presente { //Prueba comentar esto
					nroPagina := nroPaginaBase + i
					resultado[nroPagina] = entrada.Frame
					fmt.Printf("El resultado es: %v", resultado) //Prueba
				}
			} else if sub, ok := t.SubTablas[i]; ok {
				salto := intPow(config.EntriesPerPage, config.NumberOfLevels-t.Nivel)
				recorrer(sub, nivelActual+1, nroPaginaBase+i*salto)
			}
		}
	}

	recorrer(tabla, 1, 0)
	return resultado
}

//-----------------------EstabilidadGeneral-----------------------------

func obtenerMapaPaginaAFrame2(tabla *TablaDePaginas) map[int]int {
	resultado := make(map[int]int)

	var recorrer func(t *TablaDePaginas, nivelActual int, nroPaginaBase int)
	recorrer = func(t *TablaDePaginas, nivelActual int, nroPaginaBase int) {
		if t == nil {
			return
		}

		if t.Nivel == config.NumberOfLevels {
			for i, entrada := range t.Entradas {
				if entrada != nil && entrada.Presente {
					nroPagina := nroPaginaBase + i
					resultado[nroPagina] = entrada.Frame
				}
			}
		} else {
			//salto := intPow(config.EntriesPerPage, config.NumberOfLevels-t.Nivel) //Prueba comentar
			for i, sub := range t.SubTablas {
				salto := intPow(config.EntriesPerPage, config.NumberOfLevels-t.Nivel) //Prueba moverlo
				recorrer(sub, nivelActual+1, nroPaginaBase+i*salto)
			}
		}
	}

	recorrer(tabla, 1, 0)
	return resultado
}

// Funcion auxiliar para potencia
func intPow(a, b int) int {
	result := 1
	for i := 0; i < b; i++ {
		result *= a
	}
	return result
}

// TRADUCCION Y ACCESO A DIRECCIONES

// Traduccion de direccion logica a direccion fisica
func TraducirDireccionLogica(pid int, direccionLogica int) (int, error) {
	pageSize := config.PageSize
	entriesPerPage := config.EntriesPerPage
	numLevels := config.NumberOfLevels

	numPagina := direccionLogica / pageSize
	desplazamiento := direccionLogica % pageSize

	indices := make([]int, numLevels)
	for i := 0; i < numLevels; i++ {
		potencia := int(math.Pow(float64(entriesPerPage), float64(numLevels-i-1)))
		indices[i] = (numPagina / potencia) % entriesPerPage
	}
	muProcessMemoryMap.Lock()
	proc, ok := processMemoryMap[pid]
	muProcessMemoryMap.Unlock()
	if !ok || proc.TablasPaginas == nil {
		return -1, fmt.Errorf("no hay tabla de páginas para PID %d", pid)
	}

	tabla := proc.TablasPaginas
	for i := 0; i < numLevels-1; i++ {
		time.Sleep(time.Duration(config.MemoryDelay) * time.Millisecond)
		muProcessMemoryMap.Lock()
		proc.Metricas.AccesosTP++
		muProcessMemoryMap.Unlock()
		Logger.Info(fmt.Sprintf("## PID: %d - Acceso a tabla de páginas - Nivel: %d - Entrada: %d", pid, i, indices[i]))

		sub := tabla.SubTablas[indices[i]]
		if sub == nil {
			return -1, fmt.Errorf("subtabla faltante en nivel %d para índice %d", i, indices[i])
		}
		tabla = sub
	}

	time.Sleep(time.Duration(config.MemoryDelay) * time.Millisecond)
	muProcessMemoryMap.Lock()
	proc.Metricas.AccesosTP++
	muProcessMemoryMap.Unlock()
	Logger.Info(fmt.Sprintf("## PID: %d - Acceso a tabla de páginas - Nivel: %d - Entrada: %d", pid, numLevels-1, indices[numLevels-1]))

	entradaFinal := tabla.Entradas[indices[numLevels-1]]
	if entradaFinal == nil || !entradaFinal.Presente {
		return -1, fmt.Errorf("la página %d no está presente en memoria", numPagina)
	}

	return entradaFinal.Frame*pageSize + desplazamiento, nil
}

//SUSPENSION Y RESTAURACION

// Guarda el contenido del proceso en el archivo swap
/*unc SuspenderProceso(pid int) error {
	Logger.Info(" Pedido de suspensión recibido", slog.Int("PID", pid))

	muProcessMemoryMap.Lock()
	tabla := processMemoryMap[pid].TablasPaginas
	muProcessMemoryMap.Unlock()
	if tabla == nil {
		return fmt.Errorf("no hay tabla de páginas para PID %d", pid)
	}

	framesDisponibles := contarFramesLibres()                                                                       //Prueba
	fmt.Printf("Previo al SWAP de %d, había %d de memoria disponible ", pid, (framesDisponibles * config.PageSize)) //Prueba

	pageSize := config.PageSize
	swapOffset := 0
	swapMap := make(map[int]int)

	// Abrir archivo de swap
	//muProteccionFileSWAP.Lock()         //Prueba proteger FileSwap
	//defer muProteccionFileSWAP.Unlock() //Prueba proteger FileSwap
	file, err := os.OpenFile(config.SwapfilePath, os.O_CREATE|os.O_RDWR|os.O_APPEND, 0644)
	if err != nil {
		return fmt.Errorf("no se pudo abrir swap: %v", err)
	}
	defer file.Close()

	// Suspender página por página
	fmt.Printf("La tabla al susp es: %+v\n", tabla)
	fmt.Printf("Las entradas al susp son: %+v\n", tabla.Entradas)
	frames := recolectarFrames(tabla)
	fmt.Printf("Y al susp sus frames son: %v", frames) //Prueba
	var mapaPaginaFrame map[int]int
	if config.TamanioMemoria == 4096 {
		mapaPaginaFrame = obtenerMapaPaginaAFrame2(tabla)
	} else {
		mapaPaginaFrame = obtenerMapaPaginaAFrame1(tabla)
	}

	fmt.Printf("En susp el mapaPaginaFrame es: %v", mapaPaginaFrame) //Prueba
	keys := make([]int, 0, len(mapaPaginaFrame))
	for k := range mapaPaginaFrame {
		keys = append(keys, k)
	}
	sort.Ints(keys)
	fmt.Printf("En susp las keys son %v", keys) //Prueba
	for _, numPagina := range keys {
		frame := mapaPaginaFrame[numPagina]
		offsetActual, _ := file.Seek(0, io.SeekEnd)
		swapOffset = int(offsetActual)

		ini := frame * pageSize
		fin := ini + pageSize
		muEspacioUsuario.Lock()
		contenido := EspacioUsuario[ini:fin]
		muEspacioUsuario.Unlock()

		_, err := file.Write(contenido)
		if err != nil {
			return fmt.Errorf("error al escribir en swap: %v", err)
		}
		fmt.Printf("Al susp prev el swapMap es %v y el offset %v", swapMap, swapOffset) //Prueba
		swapMap[numPagina] = swapOffset

		time.Sleep(time.Duration(config.SwapDelay) * time.Millisecond)
		Logger.Info("SWAP escritura", slog.Int("PID", pid), slog.Int("Página", numPagina), slog.Int("Offset", swapOffset))
	}

	framesDisponibles = contarFramesLibres()                                                                                  //Prueba
	fmt.Printf("En el SWAP de %d, previo a borrar hay %d de memoria disponible ", pid, (framesDisponibles * config.PageSize)) //Prueba

	// Guardar map de páginas en swap
	muProcessMemoryMap.Lock()
	fmt.Printf("El swapMap es %v \n", swapMap) //Prueba
	processMemoryMap[pid].SwapMap = swapMap
	processMemoryMap[pid].Estado = "suspendido"

	// Eliminar tablas
	processMemoryMap[pid].TablasPaginas = nil

	processMemoryMap[pid].Metricas.SwapOut++
	muProcessMemoryMap.Unlock()
	Logger.Info("Proceso suspendido y enviado a SWAP", slog.Int("PID", pid))
	// PRUEBA PARA VER TEMA DE FRAMES OCUPADOS
	framesDisponibles = contarFramesLibres()                                                                            //Prueba
	fmt.Printf("Luego del SWAP de %d, AHORA HAY %d de memoria disponible ", pid, (framesDisponibles * config.PageSize)) //Prueba

	return nil
}*/

func SuspenderProceso(pid int) error {
	Logger.Info(" Pedido de suspensión recibido", slog.Int("PID", pid))

	// 🔒 Validar proceso y tabla al inicio
	muProcessMemoryMap.Lock()
	proceso, ok := processMemoryMap[pid]
	if !ok || proceso == nil {
		muProcessMemoryMap.Unlock()
		return fmt.Errorf("PID %d no existe en memoria", pid)
	}
	if proceso.TablasPaginas == nil {
		muProcessMemoryMap.Unlock()
		return fmt.Errorf("PID %d ya está suspendido o finalizado", pid)
	}
	tabla := proceso.TablasPaginas
	muProcessMemoryMap.Unlock()

	// Frames disponibles antes de suspender
	framesDisponibles := contarFramesLibres()
	fmt.Printf("Previo al SWAP de %d, había %d bytes de memoria disponible\n",
		pid, (framesDisponibles * config.PageSize))

	pageSize := config.PageSize
	swapOffset := 0
	swapMap := make(map[int]int)

	// Abrir archivo de swap
	muProteccionFileSWAP.Lock()
	file, err := os.OpenFile(config.SwapfilePath, os.O_CREATE|os.O_RDWR|os.O_APPEND, 0644)
	muProteccionFileSWAP.Unlock()
	if err != nil {
		return fmt.Errorf("no se pudo abrir swap: %v", err)
	}
	defer file.Close()

	// Obtener mapa de páginas a frames de forma protegida
	var mapaPaginaFrame map[int]int
	if config.TamanioMemoria == 4096 {
		mapaPaginaFrame = obtenerMapaPaginaAFrame2(tabla)
	} else {
		mapaPaginaFrame = obtenerMapaPaginaAFrame1(tabla)
	}

	// Ordenar las páginas
	keys := make([]int, 0, len(mapaPaginaFrame))
	for k := range mapaPaginaFrame {
		keys = append(keys, k)
	}
	sort.Ints(keys)

	// Suspender cada página
	for _, numPagina := range keys {
		frame := mapaPaginaFrame[numPagina]
		offsetActual, _ := file.Seek(0, io.SeekEnd)
		swapOffset = int(offsetActual)

		ini := frame * pageSize
		fin := ini + pageSize

		// Validar rango de memoria
		if fin > len(EspacioUsuario) {
			return fmt.Errorf("acceso fuera de rango al suspender PID %d (frame=%d)", pid, frame)
		}

		muEspacioUsuario.Lock()
		contenido := make([]byte, pageSize)
		copy(contenido, EspacioUsuario[ini:fin])
		muEspacioUsuario.Unlock()

		if _, err := file.Write(contenido); err != nil {
			return fmt.Errorf("error al escribir en swap: %v", err)
		}

		swapMap[numPagina] = swapOffset

		time.Sleep(time.Duration(config.SwapDelay) * time.Millisecond)
		Logger.Info("SWAP escritura",
			slog.Int("PID", pid), slog.Int("Página", numPagina), slog.Int("Offset", swapOffset))
	}

	// Actualizar estado del proceso de forma protegida
	muProcessMemoryMap.Lock()
	if _, ok := processMemoryMap[pid]; !ok {
		muProcessMemoryMap.Unlock()
		return fmt.Errorf("PID %d fue eliminado mientras se suspendía", pid)
	}

	processMemoryMap[pid].SwapMap = swapMap
	processMemoryMap[pid].Estado = "suspendido"
	processMemoryMap[pid].TablasPaginas = nil
	processMemoryMap[pid].Metricas.SwapOut++
	muProcessMemoryMap.Unlock()

	// Frames disponibles al final
	framesDisponibles = contarFramesLibres()
	fmt.Printf("Luego del SWAP de %d, AHORA HAY %d bytes de memoria disponible\n",
		pid, (framesDisponibles * config.PageSize))

	Logger.Info("Proceso suspendido y enviado a SWAP", slog.Int("PID", pid))
	return nil
}

// Recupera el contenido desde swap y reasigna marcos
func RestaurarProceso(pid int) error {
	framesDisponibles := contarFramesLibres()                                                                            //Prueba
	fmt.Printf("Previo a restaurar %d, AHORA HAY %d de memoria disponible ", pid, (framesDisponibles * config.PageSize)) //Prueba

	muProcessMemoryMap.Lock()
	elProceso := processMemoryMap[pid]
	fmt.Printf("El proceso al rest es: %+v\n", processMemoryMap[pid])               //Prueba
	fmt.Printf("Y su tabla al rest es: %+v\n", processMemoryMap[pid].TablasPaginas) //Prueba
	muProcessMemoryMap.Unlock()
	fmt.Printf("El tamanio es %d", elProceso.Tamanio) //Prueba
	/* //Crea uno nuevo, pero después lo de root lo pisa
	paginasNecesarias := int(math.Ceil(float64(elProceso.Tamanio) / float64(config.PageSize)))
	tabla := crearTablasParaProceso(elProceso, paginasNecesarias)                   //Puede ser importante para busqueda problema pedir memoria
	elProceso.TablasPaginas = tabla                                                 //Puede ser importante para busqueda problema pedir memoria
	*/
	fmt.Printf("Y su tabla al rest es: %+v\n", processMemoryMap[pid].TablasPaginas) //Prueba
	swapMap := elProceso.SwapMap

	framesDisponibles = contarFramesLibres()                                                                       //Prueba
	fmt.Printf("En restaurar %d, AHORA HAY %d de memoria disponible ", pid, (framesDisponibles * config.PageSize)) //Prueba

	if swapMap == nil {
		return fmt.Errorf("no hay páginas registradas en SWAP para PID %d", pid)
	}
	//muProteccionFileSWAP.Lock()         //Prueba proteger FileSwap
	//defer muProteccionFileSWAP.Unlock() //Prueba proteger FileSwap
	file, err := os.Open(config.SwapfilePath)
	if err != nil {
		return fmt.Errorf("no se pudo abrir swap: %v", err)
	}
	defer file.Close()

	pageSize := config.PageSize
	niveles := config.NumberOfLevels
	root := &TablaDePaginas{Nivel: 1, Entradas: map[int]*EntradaPagina{}, SubTablas: map[int]*TablaDePaginas{}}

	// ⚠️ Asignamos la raíz para que buscarFrameLibre lo vea
	muProcessMemoryMap.Lock()
	processMemoryMap[pid].TablasPaginas = root
	muProcessMemoryMap.Unlock()

	// 🔧 Ordenar páginas antes de restaurar
	paginas := make([]int, 0, len(swapMap))
	for pagina := range swapMap {
		paginas = append(paginas, pagina)
	}
	sort.Ints(paginas)
	fmt.Printf("El swapMap es %d y las páginas son %d \n", swapMap, paginas) //Prueba
	for _, pagina := range paginas {
		muProcessMemoryMap.Lock()
		offset := swapMap[pagina]
		muProcessMemoryMap.Unlock()

		// Calcular índices multinivel
		indices := make([]int, niveles)
		for j := 0; j < niveles; j++ {
			potencia := intPow(config.EntriesPerPage, niveles-j-1)
			indices[j] = (pagina / potencia) % config.EntriesPerPage
		}

		actual := root
		for j := 0; j < niveles-1; j++ {
			if actual.SubTablas[indices[j]] == nil {
				actual.SubTablas[indices[j]] = &TablaDePaginas{
					Nivel:     actual.Nivel + 1,
					Entradas:  map[int]*EntradaPagina{},
					SubTablas: map[int]*TablaDePaginas{},
				}
			}
			actual = actual.SubTablas[indices[j]]
		}

		//  buscarFrameLibre ahora ve lo que ya se asignó
		marco := buscarFrameLibre()
		actual.Entradas[indices[niveles-1]] = &EntradaPagina{
			Frame:    marco,
			Presente: true,
		}
		fmt.Printf("Las entradas del actual son: %v", actual.Entradas) //Prueba
		buffer := make([]byte, pageSize)
		file.Seek(int64(offset), io.SeekStart)
		_, err := file.Read(buffer)
		if err != nil {
			return fmt.Errorf("error leyendo página %d de SWAP: %v", pagina, err)
		}
		muEspacioUsuario.Lock()
		copy(EspacioUsuario[marco*pageSize:(marco+1)*pageSize], buffer)
		muEspacioUsuario.Unlock()

		//  Limpiar página del mapa de SWAP
		muProcessMemoryMap.Lock()
		delete(processMemoryMap[pid].SwapMap, pagina)
		muProcessMemoryMap.Unlock()

		time.Sleep(time.Duration(config.SwapDelay) * time.Millisecond)
		Logger.Info("SWAP lectura", slog.Int("PID", pid), slog.Int("Página", pagina), slog.Int("Marco", marco))
	}
	muProcessMemoryMap.Lock()
	processMemoryMap[pid].Estado = "activo"
	processMemoryMap[pid].SwapMap = nil
	processMemoryMap[pid].Metricas.SwapIn++
	muProcessMemoryMap.Unlock()

	Logger.Info("Proceso restaurado desde SWAP", slog.Int("PID", pid))
	return nil
}

// DUMP_MEMORY
func GenerarMemoryDumpDeProceso(pid int) error {
	muProcessMemoryMap.Lock()
	if _, ok := processMemoryMap[pid]; !ok || processMemoryMap[pid].Estado != "activo" {
		muProcessMemoryMap.Unlock()
		return fmt.Errorf("el proceso PID %d no está activo o no existe", pid)
	}

	tabla := processMemoryMap[pid].TablasPaginas
	muProcessMemoryMap.Unlock()
	if tabla == nil {
		return fmt.Errorf("no existe tabla de páginas para PID %d", pid)
	}

	now := time.Now().Format("2006-01-02_15-04-05")
	nombreArchivo := fmt.Sprintf("%sdump_PID%d_%s.dmp", config.DumpPath, pid, now)

	err := os.MkdirAll(config.DumpPath, 0755)
	if err != nil {
		return fmt.Errorf("error creando carpeta dump: %v", err)
	}

	file, err := os.Create(nombreArchivo)
	if err != nil {
		return fmt.Errorf("error creando archivo dump: %v", err)
	}
	defer file.Close()

	writer := bufio.NewWriter(file)
	pageSize := config.PageSize

	frames := recolectarFrames(tabla)
	if len(frames) == 0 {
		Logger.Warn(fmt.Sprintf("No se encontraron frames ocupados para PID %d", pid))
	}
	//  Ordenar marcos de menor a mayor para que el dump sea prolijo
	sort.Ints(frames)
	for _, frame := range frames {
		inicio := frame * pageSize
		fin := inicio + pageSize

		fmt.Fprintf(writer, "Marco #%d:\n", frame)
		muEspacioUsuario.Lock()
		datos := EspacioUsuario[inicio:fin]
		muEspacioUsuario.Unlock()
		fmt.Fprintf(writer, "% X\n\n", datos)
	}

	writer.Flush()
	Logger.Info("Dump de proceso generado",
		slog.Int("PID", pid),
		slog.String("Archivo", nombreArchivo),
	)
	return nil
}
