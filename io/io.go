package main

import (
	//"bytes"
	"encoding/json"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"strconv"
	"sync"
	"time"

	"github.com/sisoputnfrba/tp-golang/io/globals"
	"github.com/sisoputnfrba/tp-golang/io/utils"
)

// aeae1
type PeticionIO struct {
	PID         int    `json:"pid"`
	Dispositivo string `json:"dispositivo"`
	Tiempo      int    `json:"tiempo"`
}

var (
	colaIO []PeticionIO
	//procesando  bool
	//tickIO      = time.NewTicker(10 * time.Millisecond)
	esperandoIO = make(chan struct{}, 1)
	MuColaIO    sync.Mutex
	MuPeticion  sync.Mutex
)

// Get preferred outbound ip of this machine
func GetOutboundIP() net.IP {
	conn, err := net.Dial("udp", "8.8.8.8:80")
	if err != nil {
		log.Fatal(err)
	}
	defer conn.Close()

	localAddr := conn.LocalAddr().(*net.UDPAddr)

	return localAddr.IP
}

/*
func manejarOperacionIO(w http.ResponseWriter, r *http.Request) {
	utils.MuAceptarProceso.Lock()
	var req PeticionIO
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "JSON inválido", http.StatusBadRequest)
		return
	}
	log.Printf(" Pedido de IO recibido - PID: %d, Tiempo: %d", req.PID, req.Tiempo)
	colaIO = append(colaIO, req)
	utils.MuAceptarProceso.Unlock()
	select {
	case esperandoIO <- struct{}{}:
	default:
	}
	iniciarProcesamientoIO()
	w.WriteHeader(http.StatusOK)
}*/

func manejarOperacionIO(w http.ResponseWriter, r *http.Request) {
	var req PeticionIO
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "JSON inválido", http.StatusBadRequest)
		return
	}
	log.Printf(" Pedido de IO recibido - PID: %d, Tiempo: %d", req.PID, req.Tiempo)

	MuColaIO.Lock()
	colaIO = append(colaIO, req)
	MuColaIO.Unlock()

	select {
	case esperandoIO <- struct{}{}:
	default:
	}
	w.WriteHeader(http.StatusOK)
}

/*
	func iniciarProcesamientoIO() {
		go func() {

			actual := colaIO[0]
			colaIO = colaIO[1:]
			log.Printf(" ## PID: %d - Inicio de IO - Tiempo: %d", actual.PID, actual.Tiempo)
			utils.Logger.Info(fmt.Sprintf("## PID: %d - Inicio de IO - Tiempo: %d", actual.PID, actual.Tiempo))
			utils.MuProcesoActual.Lock()
			globals.PeticionActual = globals.PeticionIO{
				PID:         actual.PID,
				Dispositivo: globals.NombreDispositivo,
				Tiempo:      actual.Tiempo,
			}
			utils.MuProcesoActual.Unlock()
			// Simulamos el IO bloqueante con Sleep
			time.Sleep(time.Duration(actual.Tiempo) * time.Millisecond)

			log.Printf(" ## PID: %d - Fin de IO", actual.PID)
			utils.Logger.Info(fmt.Sprintf("## PID: %d - Fin de IO", actual.PID))
			utils.NotificarFinIO(actual.PID, globals.NombreDispositivo, globals.ConfigGlobal.IpIO, globals.ConfigGlobal.PuertoIO)

		}()
	}
*/
func procesadorCentralIO() {
	for {
		<-esperandoIO
		MuColaIO.Lock()
		if len(colaIO) == 0 {
			MuColaIO.Unlock()
			continue
		}
		actual := colaIO[0]
		colaIO = colaIO[1:]
		MuColaIO.Unlock()

		log.Printf(" ## PID: %d - Inicio de IO - Tiempo: %d", actual.PID, actual.Tiempo)
		utils.Logger.Info(fmt.Sprintf("## PID: %d - Inicio de IO - Tiempo: %d", actual.PID, actual.Tiempo))

		utils.MuProcesoActual.Lock()
		globals.PeticionActual = globals.PeticionIO{
			PID:         actual.PID,
			Dispositivo: globals.NombreDispositivo,
			Tiempo:      actual.Tiempo,
		}
		utils.MuProcesoActual.Unlock()

		time.Sleep(time.Duration(actual.Tiempo) * time.Millisecond)

		log.Printf(" ## PID: %d - Fin de IO", actual.PID)
		utils.Logger.Info(fmt.Sprintf("## PID: %d - Fin de IO", actual.PID))
		utils.NotificarFinIO(actual.PID, globals.NombreDispositivo, globals.ConfigGlobal.IpIO, globals.ConfigGlobal.PuertoIO)
	}
}

func manejarHandshake(w http.ResponseWriter, r *http.Request) {
	fmt.Fprintln(w, "Hola, soy el IO")
}

func main() {
	if len(os.Args) < 3 {
		log.Fatal("Debe ingresar el nombre del dispositivo IO como argumento y que número de instancia IO es: ./bin/io [nombre] [instancia]")
	}
	nombreIO := os.Args[1]
	instanciaIO := os.Args[2]
	instanciaIONum, err := strconv.Atoi(instanciaIO)
	if err != nil {
		log.Fatal("Se ingresó un número de instancia no válido")
	}
	globals.NombreDispositivo = nombreIO
	globals.ConfigGlobal = utils.CargarConfig("io/config.json")
	utils.InitLogger(globals.ConfigGlobal.LogLevel)

	http.HandleFunc("/handshake", manejarHandshake)
	http.HandleFunc("/io", manejarOperacionIO)

	ipdelamaquina := GetOutboundIP()
	ipcomostring := ipdelamaquina.String()
	fmt.Println("El ip como string es:", ipcomostring)
	globals.ConfigGlobal.IpIO = ipcomostring
	globals.ConfigGlobal.PuertoIO += instanciaIONum

	//go iniciarProcesamientoIO()

	go func() {
		err := utils.HacerHandshakeConKernel("IO", ipcomostring, globals.ConfigGlobal.PuertoIO, nombreIO) //Pruebo mandando ipcomostring
		if err != nil {
			log.Println("Error al hacer handshake con el Kernel:", err)
		}
	}()
	// Manejo de señales
	go utils.EsperarSenales(nombreIO, ipcomostring, globals.ConfigGlobal.PuertoIO)
	puertoAEscuchar := fmt.Sprintf(":%d", globals.ConfigGlobal.PuertoIO)
	log.Printf("IO [%s] escuchando en %s...\n", nombreIO, puertoAEscuchar)
	go procesadorCentralIO()
	log.Fatal(http.ListenAndServe(puertoAEscuchar, nil))
}
