package main

import (
	"bytes"
	"encoding/json"
	"fmt"


	"log"
	"net"
	"net/http"
	"os"
	"strings"

	"strconv"

	"github.com/sisoputnfrba/tp-golang/cpu/globals"
	"github.com/sisoputnfrba/tp-golang/cpu/logger"
	"github.com/sisoputnfrba/tp-golang/cpu/utils"
)

var ipcomostring string

// Esta función maneja solicitudes en /handshake
func manejarHandshake(respuesta http.ResponseWriter, solicitud *http.Request) {
	fmt.Fprintln(respuesta, "Hola, soy la CPU ")
}

var puertoCPU int

func GetOutboundIP() net.IP {
	conn, err := net.Dial("udp", "8.8.8.8:80")
	if err != nil {
		log.Fatal(err)
	}
	defer conn.Close()

	localAddr := conn.LocalAddr().(*net.UDPAddr)

	return localAddr.IP
}

func notificarFinEjecucionConPC(pid int, motivo string, pc int, operandos []string) {

	url := fmt.Sprintf("http://%s:%d/cpu_finalizo", globals.ConfigCPU.IPKernel, globals.ConfigCPU.PuertoKernel)

	var datos struct {
		PID         int     `json:"pid"`
		Motivo      string  `json:"motivo"`
		PC          int     `json:"pc"`
		CPU         string  `json:"cpu"`
		Puerto      string  `json:"puerto"`
		Dispositivo string  `json:"dispositivo"` // es para io
		Tiempo      int     `json:"tiempo"`      // es para io
	}
	datos.Motivo = motivo
	datos.PID = pid
	datos.PC = pc
	datos.Puerto = strconv.Itoa(puertoCPU)
	datos.CPU = ipcomostring

	if motivo == "IO" {
		datos.Dispositivo = operandos[0]
		logger.Debugf("Ejecutando I/O con dispositivo: %s", datos.Dispositivo)
		num, err := strconv.Atoi(operandos[1])
		if err != nil {
			fmt.Println("Error:", err)
		}
		datos.Tiempo = num
		logger.Debugf("Ejecutando I/O con tiempo: %s", datos.Tiempo)
	}

	jsonData, _ := json.Marshal(datos)
	http.Post(url, "application/json", bytes.NewBuffer(jsonData))
	fmt.Printf("datos que estamos ingresando haci el Kernel:  %v", datos)
}

type DumpMemoryRequest struct {
	PID int `json:"pid"`
}

// kernelURL debería ser una variable global o pasada como parámetro
/* //Comentamos esta función porque ahora no se usa luego del cambio para evitar doble llamado de syscall DUMP_MEMORY
func syscallDUMP(pid int, kernelURL string) error {
	url := fmt.Sprintf("%s/syscall/DUMP_MEMORY", kernelURL)
	body := DumpMemoryRequest{PID: pid}
	jsonBody, err := json.Marshal(body)
	if err != nil {
		return fmt.Errorf("error al serializar JSON: %w", err)
	}
	resp, err := http.Post(url, "application/json", bytes.NewBuffer(jsonBody))
	if err != nil {
		return fmt.Errorf("error al enviar syscall DUMP_MEMORY al Kernel: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("kernel devolvió código HTTP inesperado: %d", resp.StatusCode)
	}

	return nil
}
*/

func manejarExec(w http.ResponseWriter, r *http.Request) {
	var tempPCB utils.PCB
	if err := json.NewDecoder(r.Body).Decode(&tempPCB); err != nil {
		http.Error(w, "JSON inválido", http.StatusBadRequest)
		return
	}

	pcb := &tempPCB // puntero al PCB original
	go ejecutarPCB(pcb)

	w.WriteHeader(http.StatusOK)
	fmt.Fprintln(w, "PCB recibido correctamente")
}

func ejecutarPCB(pcb *utils.PCB) {
	memoriaURL := fmt.Sprintf("http://%s:%d", globals.ConfigCPU.IPMemoria, globals.ConfigCPU.PuertoMemoria)
	kernelURL := fmt.Sprintf("http://%s:%d", globals.ConfigCPU.IPKernel, globals.ConfigCPU.PuertoKernel)

	

	// 1. FETCH

	for {

		logger.Infof("## PID: %d - FETCH - Program Counter: %d", pcb.PID, pcb.PC)
		fmt.Printf("[CPU] --> Solicitando instrucción para PID=%d, PC=%d\n", pcb.PID, pcb.PC)



		instrStr, err := utils.FetchInstruction(pcb.PID, pcb.PC, memoriaURL)
		if err != nil {
			logger.Logger.Error("Fetch falló", "PID", pcb.PID, "PC", pcb.PC, "error", err)
			return
		}

		if utils.CheckInterrupt(pcb.PID) {
			logger.Logger.Info("Proceso interrumpido ", "PID", pcb.PID)
			logger.Logger.Info("## Llega interrupción al puerto Interrupt")
			
			notificarFinEjecucionConPC(pcb.PID, "INTERRUPCION", pcb.PC, nil)
			return
		}

		if instrStr == "" {
			logger.Infof("PID %d: Fin del pseudocódigo, enviando EXIT al Kernel", pcb.PID)
	
			notificarFinEjecucionConPC(pcb.PID, "EXIT", pcb.PC, nil,)
			return
		}

		// 2. DECODE
		instr := utils.Decode(instrStr)
		logger.Infof("## PID: %d - Ejecutando: %s - %s", pcb.PID, instr.Nombre, strings.Join(instr.Operandos, " "))
		fmt.Printf("Ejecutando instrucción para PID %d: %s\n", pcb.PID, instr.Nombre)

		switch instr.Nombre {

		case "NO_OP", "NOOP":
			logger.Debugf("Ejecutando NO_OP")

			/*interrumpido := utils.CheckInterrupt(pcb.PID)
			if interrumpido {
				logger.Logger.Info("Proceso interrumpido", "PID", pcb.PID)
				logger.Logger.Info("## Llega interrupción al puerto Interrupt")

				notificarFinEjecucionConPC(pcb.PID, "INTERRUPCION", pcb.PC, nil)
				return
			}*/
			pcb.PC++
			
			notificarFinEjecucionConPC(pcb.PID, "NOOP", pcb.PC, nil)

		case "READ":
			if len(instr.Operandos) < 2 {
				logger.Logger.Error("Instrucción READ mal formada", "operandos", instr.Operandos)
				break
			}

			direccionLogica, _ := strconv.Atoi(instr.Operandos[0])
			tamanio, _ := strconv.Atoi(instr.Operandos[1])
			direccionFisica, err := TraducirDireccion(pcb.PID, direccionLogica)
			if err != nil {
				logger.Logger.Error("Error en traducción para READ", "error", err)
				break
			}

			numPagina := direccionLogica / globals.ConfigCPU.PageSize
			offset := direccionLogica % globals.ConfigCPU.PageSize

			//  CON CACHÉ
			if globals.ConfigCPU.CacheEntradas > 0 {
				if entrada, ok := utils.CacheGlobal.Buscar(pcb.PID, numPagina); ok {
					// HIT
					entrada.Usada = true
					fin := offset + tamanio
					if fin > len(entrada.Contenido) {
						fin = len(entrada.Contenido)
					}
					valor := string(entrada.Contenido[offset:fin])
					logger.Logger.Info(fmt.Sprintf("PID: %d - Acción: LEER (cache) - Dirección Física: %d - Valor: %s", pcb.PID, direccionFisica, valor))

				} else {
					//  MISS → GET página completa y guardar en caché
					body := map[string]interface{}{
						"pid":              pcb.PID,
						"direccion_fisica": (direccionFisica / globals.ConfigCPU.PageSize) * globals.ConfigCPU.PageSize,
					}
					jsonBody, _ := json.Marshal(body)
					url := fmt.Sprintf("http://%s:%d/pagina_completa", globals.ConfigCPU.IPMemoria, globals.ConfigCPU.PuertoMemoria)
					resp, err := http.Post(url, "application/json", bytes.NewBuffer(jsonBody))
					if err != nil {
						logger.Logger.Error("Error al hacer POST a /pagina_completa", "error", err)
						break
					}
					defer resp.Body.Close()

					var resultado struct {
						Contenido string `json:"contenido"`
					}
					if err := json.NewDecoder(resp.Body).Decode(&resultado); err != nil {
						logger.Logger.Error("Error al decodificar respuesta de /pagina_completa", "error", err)
						break
					}

					victima, reemplazo := utils.CacheGlobal.Agregar(
						pcb.PID,
						numPagina,
						direccionFisica/globals.ConfigCPU.PageSize,
						[]byte(resultado.Contenido),
						false, // Es un READ, así que no está modificada
					)

					if reemplazo && victima.Modificada {
						utils.CacheGlobal.WriteBackSiNecesario(victima)
					}

					// Leer desde entrada agregada
					contenidoBytes := []byte(resultado.Contenido)
					fin := offset + tamanio
					if offset >= len(contenidoBytes) {
						logger.Logger.Error("READ fuera de rango", "offset", offset, "len", len(contenidoBytes))
					} else {
						if fin > len(contenidoBytes) {
							fin = len(contenidoBytes)
						}
						valor := string(contenidoBytes[offset:fin])
						logger.Logger.Info(fmt.Sprintf("PID: %d - Acción: LEER (memoria) - Dirección Física: %d - Valor: %s", pcb.PID, direccionFisica, valor))
					}
				}
			} else {
				// SIN CACHÉ → POST a /lectura
				body := map[string]interface{}{
					"pid":              pcb.PID,
					"direccion_fisica": direccionFisica,
					"tamanio":          tamanio,
				}
				jsonBody, _ := json.Marshal(body)
				url := fmt.Sprintf("http://%s:%d/lectura", globals.ConfigCPU.IPMemoria, globals.ConfigCPU.PuertoMemoria)
				resp, err := http.Post(url, "application/json", bytes.NewBuffer(jsonBody))
				if err != nil {
					logger.Logger.Error("Error al hacer POST a /lectura", "error", err)
					break
				}
				defer resp.Body.Close()

				var resultado struct {
					Valor string `json:"valor"`
				}
				if err := json.NewDecoder(resp.Body).Decode(&resultado); err != nil {
					logger.Logger.Error("Error al decodificar respuesta de /lectura", "error", err)
					break
				}

				logger.Logger.Info(fmt.Sprintf("PID: %d - Acción: LEER - Dirección Física: %d - Valor: %s", pcb.PID, direccionFisica, resultado.Valor))
			}

			pcb.PC++
			
			notificarFinEjecucionConPC(pcb.PID, "READ", pcb.PC, nil)
		case "WRITE":
			if len(instr.Operandos) < 2 {
				logger.Logger.Error("Instrucción WRITE mal formada", "operandos", instr.Operandos)
				break
			}

			direccionLogica, _ := strconv.Atoi(instr.Operandos[0])
			valor := instr.Operandos[1]

			// Paso 1: traducir a dirección física
			direccionFisica, err := TraducirDireccion(pcb.PID, direccionLogica)
			if err != nil {
				logger.Logger.Error("Error en traducción para WRITE", "error", err)
				break
			}

			// Paso 2: buscar en la caché
			numPagina := direccionLogica / globals.ConfigCPU.PageSize
			offset := direccionLogica % globals.ConfigCPU.PageSize

			if globals.ConfigCPU.CacheEntradas > 0 {
				// Caché habilitada
				if entrada, ok := utils.CacheGlobal.Buscar(pcb.PID, numPagina); ok {
					// Cache hit
					copy(entrada.Contenido[offset:], []byte(valor))
					entrada.Modificada = true
					entrada.Usada = true
					logger.Logger.Info(fmt.Sprintf(
						"PID: %d - Acción: ESCRIBIR (cache) - Dirección Física: %d - Valor: %s",
						pcb.PID, direccionFisica, valor,
					))
				} else {
					// Cache miss → obtener página completa de memoria
					// 1. Pedir página real desde Memoria
					paginaInicio := (direccionFisica / globals.ConfigCPU.PageSize) * globals.ConfigCPU.PageSize
					body := map[string]interface{}{
						"pid":              pcb.PID,
						"direccion_fisica": paginaInicio,
					}
					jsonBody, _ := json.Marshal(body)
					url := fmt.Sprintf("http://%s:%d/pagina_completa", globals.ConfigCPU.IPMemoria, globals.ConfigCPU.PuertoMemoria)
					resp, err := http.Post(url, "application/json", bytes.NewBuffer(jsonBody))
					if err != nil {
						logger.Logger.Error("Error al hacer POST a /pagina_completa", "error", err)
						break
					}
					// Manejar errores

					var resultado struct {
						Contenido string `json:"contenido"`
					}
					_ = json.NewDecoder(resp.Body).Decode(&resultado)
					contenidoBytes := []byte(resultado.Contenido)

					// 2. Modificar ese contenido
					copy(contenidoBytes[offset:], []byte(valor))

					// 3. Agregar a caché
					utils.CacheGlobal.Agregar(
						pcb.PID,
						numPagina,
						direccionFisica/globals.ConfigCPU.PageSize,
						contenidoBytes,
						true, // Modificada
					)

				}
			} else {
				// Caché deshabilitada → acceso directo a Memoria

				if offset+len(valor) > globals.ConfigCPU.PageSize {
					logger.Logger.Warn("Truncando valor para que no exceda la página", "original", valor)
					valor = valor[:globals.ConfigCPU.PageSize-offset]
				}
				logger.Logger.Info(fmt.Sprintf("PID: %d - Acción: ESCRIBIR - Dirección Física: %d - Valor: %s", pcb.PID, direccionFisica, valor))

				// Armar body JSON
				body := map[string]interface{}{
					"pid":              pcb.PID,
					"direccion_fisica": direccionFisica,
					"contenido":        valor,
					"tamanio":          len(valor), // muy importante
				}

				jsonData, err := json.Marshal(body)
				if err != nil {
					logger.Logger.Error("Error serializando body de escritura", "err", err)
					return
				}
				url := fmt.Sprintf("http://%s:%d/escritura", globals.ConfigCPU.IPMemoria, globals.ConfigCPU.PuertoMemoria)

				resp, err := http.Post(url, "application/json", bytes.NewBuffer(jsonData))
				if err != nil {
					logger.Logger.Error("Error al hacer POST a /escribir", "err", err)
					return
				}
				defer resp.Body.Close()

				if resp.StatusCode != http.StatusOK {
					logger.Logger.Error("Respuesta inválida de Memoria en escritura", "status", resp.StatusCode)
					return
				}
			}

			pcb.PC++

			// Check Interrupt
			/*interrumpido := utils.CheckInterrupt(pcb.PID)
			if interrumpido {
				logger.Logger.Info("Proceso interrumpido", "PID", pcb.PID)
				logger.Logger.Info("## Llega interrupción al puerto Interrupt")

				notificarFinEjecucionConPC(pcb.PID, "INTERRUPCION", pcb.PC, nil)
				return
			}*/
			
			notificarFinEjecucionConPC(pcb.PID, "WRITE", pcb.PC, nil)

		case "GOTO":
			if len(instr.Operandos) < 1 {
				logger.Logger.Error("Instrucción GOTO mal formada", "operandos", instr.Operandos)
				break
			}
			nuevoPC, _ := strconv.Atoi(instr.Operandos[0])
			pcb.PC = nuevoPC
			logger.Debugf("GOTO - Cambiando PC del PID %d a %d", pcb.PC, nuevoPC)

			// Check Interrupt
			/*interrumpido := utils.CheckInterrupt(pcb.PID)
			if interrumpido {
				logger.Logger.Info("Proceso interrumpido", "PID", pcb.PID)
				logger.Logger.Info("## Llega interrupción al puerto Interrupt")
				
				notificarFinEjecucionConPC(pcb.PID, "INTERRUPCION", pcb.PC, nil)
				return
			}*/

		case "EXIT":
			logger.Debugf("Ejecutando EXIT")
	
			notificarFinEjecucionConPC(pcb.PID, "EXIT", pcb.PC, nil)
			utils.TLBGlobal.LimpiarPorPID(pcb.PID)
			utils.CacheGlobal.ELiminarProceso(pcb.PID)
			return

		case "I/O", "IO":
			if len(instr.Operandos) < 2 {
				logger.Debugf("Instrucción IO sin operandos suficientes")
				return
			}
			dispositivo := instr.Operandos[0]
			tiempo, err := strconv.Atoi(instr.Operandos[1])
			if err != nil {
				logger.Logger.Error("Tiempo inválido en instrucción IO", "valor", instr.Operandos[1])
				return
			}
			logger.Debugf("Ejecutando I/O con dispositivo: %s", dispositivo)
			logger.Debugf("Ejecutando I/O con tiempo: %d", tiempo)
			pcb.PC++
			
			notificarFinEjecucionConPC(pcb.PID, "IO", pcb.PC, instr.Operandos)
			return

		case "INIT_PROC":
			if len(instr.Operandos) < 2 {
				logger.Logger.Error("INIT_PROC mal formada", "operandos", instr.Operandos)
				break
			}
			archivo := instr.Operandos[0]
			tamanio := instr.Operandos[1]
			logger.Infof("Solicitando creación de proceso: INIT_PROC archivo=%s tamaño=%s", archivo, tamanio)
			data := map[string]interface{}{
				"archivo": archivo,
				"tamanio": tamanio,
			}
			url := kernelURL + "/creando_con_init_proc"
			jsonData, _ := json.Marshal(data)
			http.Post(url, "application/json", bytes.NewBuffer(jsonData))
			pcb.PC++

		case "DUMP_MEMORY":
			logger.Logger.Info("Solicitó syscall: DUMP_MEMORY", "pid", pcb.PID)
			//err := syscallDUMP(pcb.PID, kernelURL) //Comentamos esto para evitar doble llamado de syscall
			
			//fmt.Printf("dsps syscall")
			/*if err != nil {
				logger.Logger.Error("Error al enviar syscall DUMP_MEMORY", "error", err)
				pcb.PC++ //  aumentar PC incluso si falla (el proceso va a EXIT igual)
				notificarFinEjecucionConPC(pcb.PID, "DUMP_MEMORY", pcb.PC, nil) //debe ser EXIT 100%
				return
			}*/

			//pcb.PC++ // sumarle uno si salió bien
			notificarFinEjecucionConPC(pcb.PID, "DUMP_MEMORY", pcb.PC, nil)
			return

		default:
			logger.Debugf("Instrucción no reconocida: %s", instr.Nombre)
		}
	}
}

func main() {

	//para q cargue su ip y puerto al kernel

	if len(os.Args) < 2 {
		log.Fatal("Debe pasar el ID de la CPU como argumento (Formato CPU1)")
	}
	idCPU := os.Args[1] //Ahora esto te identifica qué config de cpu usar

	logger.InitLogger("DEBUG", idCPU)

	//Acá va a haber para que cargue un config distinto dependiendo del ID
	rutaconfig := fmt.Sprintf("cpu/configs/config_%s.json", idCPU)
	config := utils.CargarConfig(rutaconfig) //utils.CargarConfig("cpu/config.json")
	globals.ConfigCPU = &config

	ipdelamaquina := GetOutboundIP()
	ipcomostring = ipdelamaquina.String()
	fmt.Println("Segun esto, el ip es:", ipdelamaquina)
	fmt.Println("Segun esto, el ip como string es:", ipcomostring)
	globals.ConfigCPU.IPCPU = ipcomostring

	go func() {
		err := utils.HacerHandshakeConKernel("CPU", globals.ConfigCPU.IPCPU, globals.ConfigCPU.PuertoCPU, idCPU)
		if err != nil {
			logger.Logger.Error("No se pudo hacer handshake con el Kernel", "error", err)
		}
	}()
	puertoCPU = config.PuertoCPU
	logger.Logger.Info("TLB inicializada con capacidad de entradas", "Cantidad", config.EntradasTLB)

	//  Inicializar la Caché
	utils.CacheGlobal = utils.NuevaCachePaginas(config.CacheEntradas, config.CacheReemplazo)
	logger.Logger.Info("Caché inicializada", "Tamaño", config.CacheEntradas, "Algoritmo", config.CacheReemplazo)

	//  Inicializar la TLB
	utils.InitTLB(globals.ConfigCPU.EntradasTLB, globals.ConfigCPU.ReemplazoTLB)
	logger.Logger.Info("TLB inicializada", "Entradas", config.EntradasTLB)

	http.HandleFunc("/handshake", manejarHandshake)
	// http.HandleFunc("/instruccion", manejarInstruccion) //Creo que nunca se usa //Prueba
	http.HandleFunc("/exec", manejarExec)
	http.HandleFunc("/interrumpir", utils.ManejarInterrupcion)
	fmt.Println("CPU escuchando en el puerto", globals.ConfigCPU.PuertoCPU, "...")
	puertoAEscuchar := fmt.Sprintf(":%d", globals.ConfigCPU.PuertoCPU)
	if err := http.ListenAndServe(puertoAEscuchar, nil); err != nil {
		log.Fatal("No se pudo iniciar el servidor CPU: ", err)
	}

}
