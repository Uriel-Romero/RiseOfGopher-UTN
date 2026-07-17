package utils

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"

	//"time"
	"github.com/sisoputnfrba/tp-golang/cpu/globals"
	"github.com/sisoputnfrba/tp-golang/cpu/logger"
)

// Representa una instrucción decodificada
type Instruccion struct {
	Nombre             string
	Operandos          []string
	RequiereTraduccion bool
}

func Decode(linea string) Instruccion {
	logger.Logger.Debug("Decodificando línea: " + linea)
	partes := strings.Fields(linea)
	if len(partes) == 0 {
		return Instruccion{Nombre: "", Operandos: []string{}, RequiereTraduccion: false}
	}

	nombre := partes[0]
	operandos := partes[1:]

	requiereTraduccion := false
	switch nombre {
	case "READ", "WRITE":
		requiereTraduccion = true
	}

	return Instruccion{
		Nombre:             nombre,
		Operandos:          operandos,
		RequiereTraduccion: requiereTraduccion,
	}
}

/*
	func enviarAlKernel(data map[string]interface{}) {
		jsonData, _ := json.Marshal(data)
		url := "http://127.0.0.1:8001/cpu_finalizo"

		// DEBUG: Mostrar lo que se va a enviar
		logger.Debugf("[CPU] Enviando notificación al Kernel en %s con data: %+v", url, data)

		// Hacer POST al Kernel
		resp, err := http.Post(url, "application/json", bytes.NewBuffer(jsonData))
		if err != nil {
			logger.Debugf("❌ Error al enviar notificación al Kernel: %v", err)
			return
		}
		defer resp.Body.Close()

		// Confirmar éxito
		logger.Debugf("✅ Notificación al Kernel exitosa con datos: %+v", data)
	}
*/

var GlobalConfig globals.Config

func CargarConfig(ruta string) globals.Config {
	file, err := os.Open(ruta)
	if err != nil {
		log.Fatalf("No se pudo abrir config.json: %v", err)
	}
	defer file.Close()

	decoder := json.NewDecoder(file)
	if err := decoder.Decode(&GlobalConfig); err != nil {
		log.Fatalf("Error al parsear config.json: %v", err)
	}

	return GlobalConfig
}

func HacerHandshakeConKernel(modulo string, ip string, puerto int, idcpu string) error {
	datos := map[string]interface{}{
		"modulo":             modulo,
		"ip":                 ip,
		"puerto":             puerto,
		"nombre_dispositivo": idcpu,
	}

	jsonData, err := json.Marshal(datos)
	if err != nil {
		return fmt.Errorf("error serializando handshake: %w", err)
	}

	url := fmt.Sprintf("http://%s:%d/handshake", globals.ConfigCPU.IPKernel, globals.ConfigCPU.PuertoKernel) // IP y puerto del Kernel ACORDARSO DE PASARLO BIEN
	resp, err := http.Post(url, "application/json", bytes.NewBuffer(jsonData))
	if err != nil {
		return fmt.Errorf("no se pudo contactar al Kernel: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("el Kernel respondió con status: %d", resp.StatusCode)
	}

	log.Println("Handshake con Kernel enviado desde CPU")
	return nil
}

/*
func CheckInterrupt(pid int, kernelURL string) (bool, error) {
	url := fmt.Sprintf("%s/interrumpir?pid=%d", kernelURL, pid)
	resp, err := http.Get(url)
	if err != nil {
		return false, fmt.Errorf("falló la petición al Kernel para interrupción: %w", err)
	}
	defer resp.Body.Close()

	var respuesta struct {
		Interrumpir bool `json:"interrumpir"`
	}

	if err := json.NewDecoder(resp.Body).Decode(&respuesta); err != nil {
		return false, fmt.Errorf("error al decodificar respuesta JSON de interrupción: %w", err)
	}

	return respuesta.Interrumpir, nil
}
*/

var procesosInterrumpidos = make(map[int]bool)
var muInterrupciones sync.Mutex

func ManejarInterrupcion(w http.ResponseWriter, r *http.Request) {
	pidStr := r.URL.Query().Get("pid")
	if pidStr == "" {
		w.WriteHeader(http.StatusBadRequest)
		return
	}

	pid, err := strconv.Atoi(pidStr)
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}

	muInterrupciones.Lock()
	procesosInterrumpidos[pid] = true
	muInterrupciones.Unlock()

	log.Printf("⚡ Interrupción marcada para PID %d", pid)
	w.WriteHeader(http.StatusOK)
}

func CheckInterrupt(pid int) bool {
	muInterrupciones.Lock()
	defer muInterrupciones.Unlock()
	fmt.Println("CheckInterrupt para PID", pid)
	fmt.Println("Estado de mapa:", procesosInterrumpidos)
	if procesosInterrumpidos[pid] {
		delete(procesosInterrumpidos, pid)
		return true
	}
	return false
}
