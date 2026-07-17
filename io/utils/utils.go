package utils

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"sync"
	"syscall"

	"github.com/sisoputnfrba/tp-golang/io/globals"
)

var MuProcesoActual sync.Mutex
var MuAceptarProceso sync.Mutex
var MuComunicarAKernel sync.Mutex

func CargarConfig(path string) *globals.Config {
	file, err := os.Open(path)
	if err != nil {
		log.Fatalf("No se pudo abrir el archivo de configuración: %v", err)
	}
	defer file.Close()

	var cfg globals.Config
	decoder := json.NewDecoder(file)
	if err := decoder.Decode(&cfg); err != nil {
		log.Fatalf("Error al parsear config.json: %v", err)
	}

	log.Printf("Config cargada: %+v", cfg)
	return &cfg
}

func HacerHandshakeConKernel(modulo string, ip string, puerto int, nombredisp string) error {
	datos := map[string]interface{}{
		"modulo":             modulo,
		"ip":                 ip,
		"puerto":             puerto,
		"nombre_dispositivo": nombredisp,
	}

	jsonData, err := json.Marshal(datos)
	if err != nil {
		log.Fatalf("Error al serializar el handshake: %v", err)
	}
	url := fmt.Sprintf("http://%s:%d/handshake", globals.ConfigGlobal.IPKernel, globals.ConfigGlobal.PuertoKernel)

	resp, err := http.Post(url, "application/json", bytes.NewBuffer(jsonData))
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	return nil
}

type IORequest struct {
	PID    int `json:"pid"`
	Tiempo int `json:"tiempo"` // duración en segundos
}

func NotificarFinIO(pid int, dispositivo string, ip string, puerto int) {
	body := map[string]interface{}{
		"pid":    pid,
		"io":     dispositivo,
		"ip":     ip,
		"puerto": puerto,
	}
	jsonData, _ := json.Marshal(body)
	url := fmt.Sprintf("http://%s:%d/io_finalizado", globals.ConfigGlobal.IPKernel, globals.ConfigGlobal.PuertoKernel)
	MuComunicarAKernel.Lock()
	resp, err := http.Post(url, "application/json", bytes.NewBuffer(jsonData))
	MuComunicarAKernel.Unlock()
	if err != nil {
		log.Printf("Error notificando al Kernel: %v", err)
		return
	}
	MuProcesoActual.Lock()
	globals.PeticionActual = globals.PeticionIO{
		PID:         0,
		Dispositivo: "",
		Tiempo:      0,
	}
	MuProcesoActual.Unlock()
	defer resp.Body.Close()
	//Este print puede llegar a aparecer luego de que "comience" otro pedido de IO, pero eso es porque lo hace apenas resive el post de /io_finalizado
	log.Printf("📤 Notificación enviada al Kernel para PID %d (IO: %s)", pid, dispositivo)

}

/*
func EsperarSenales(dispositivo string, ip string, puerto int) {
	fmt.Print("ENtre al sign1")
	sigs := make(chan os.Signal, 1)
	signal.Notify(sigs, syscall.SIGINT, syscall.SIGTERM)
	fmt.Print("ENtre al sign222222")
	sig := <-sigs
	MuAceptarProceso.Lock()
	log.Printf("Señal recibida: %s. Notificando al Kernel y cerrando IO...", sig)
	Logger.Info(fmt.Sprintf("Señal recibida: %s. Notificando al Kernel y cerrando IO...", sig))
	log.Printf("📤 Enviando cierre del dispositivo IO [%s] al Kernel...", dispositivo) // ✅ Agregado

	body := map[string]interface{}{
		"io":     dispositivo,
		"ip":     ip,
		"puerto": puerto,
		"pid":    globals.PeticionActual.PID,
		"tiempo": globals.PeticionActual.Tiempo,
	}

	if globals.PeticionActual.Tiempo != 0 {
		log.Printf("✅ ## PID: %d - Fin de IO (Por muerte IO)", globals.PeticionActual.PID)
		Logger.Info(fmt.Sprintf("## PID: %d - Fin de IO", globals.PeticionActual.PID))
		NotificarFinIO(globals.PeticionActual.PID, dispositivo, ip, puerto)
	}
	jsonData, _ := json.Marshal(body)
	url := fmt.Sprintf("http://%s:%d/io_muere", globals.ConfigGlobal.IPKernel, globals.ConfigGlobal.PuertoKernel)
	resp, err := http.Post(url, "application/json", bytes.NewBuffer(jsonData))
	if err != nil {
		log.Printf("Error notificando al Kernel: %v", err)
		//return
	}
	resp.Body.Close()
	os.Exit(0)
}
*/

func EsperarSenales(dispositivo string, ip string, puerto int) {
	sigs := make(chan os.Signal, 1)
	signal.Notify(sigs, syscall.SIGINT, syscall.SIGTERM)

	sig := <-sigs
	MuAceptarProceso.Lock()
	defer MuAceptarProceso.Unlock() // Liberar lock aunque falle algo
	MuComunicarAKernel.Lock()
	defer MuComunicarAKernel.Unlock() //Tal vez se podría sacar porque no es necesario hacer unlock si la IO igual va a morir
	log.Printf("Señal recibida: %s. Notificando al Kernel y cerrando IO...", sig)
	Logger.Info(fmt.Sprintf("Señal recibida: %s. Notificando al Kernel y cerrando IO...", sig))
	log.Printf("📤 Enviando cierre del dispositivo IO [%s] al Kernel...", dispositivo)

	MuProcesoActual.Lock()
	pid := globals.PeticionActual.PID
	tiempo := globals.PeticionActual.Tiempo
	MuProcesoActual.Unlock()

	if tiempo != 0 {
		log.Printf("## PID: %d - Fin de IO (Por muerte IO)", pid)
		Logger.Info(fmt.Sprintf("## PID: %d - Fin de IO (Por muerte IO)", pid))
		//NotificarFinIO(pid, dispositivo, ip, puerto)
	}

	body := map[string]interface{}{
		"io":     dispositivo,
		"ip":     ip,
		"puerto": puerto,
		"pid":    pid,
		"tiempo": tiempo,
	}

	jsonData, _ := json.Marshal(body)
	url := fmt.Sprintf("http://%s:%d/io_muere", globals.ConfigGlobal.IPKernel, globals.ConfigGlobal.PuertoKernel)
	resp, err := http.Post(url, "application/json", bytes.NewBuffer(jsonData))
	if err != nil {
		log.Printf("Error notificando al Kernel: %v", err)
	} else {
		resp.Body.Close()
	}

	os.Exit(0)
}
