package globals

type Config struct {
	IPMemoria             string  `json:"ip_memory"`
	PuertoMemoria         int     `json:"port_memory"`
	SchedulerAlgorithm    string  `json:"scheduler_algorithm"`
	ReadyIngressAlgorithm string  `json:"ready_ingress_algorithm"`
	Alpha                 float64 `json:"alpha"`
	InitialEstimate       float64 `json:"initial_estimate"`
	SuspensionTime        int     `json:"suspension_time"`
	LogLevel              string  `json:"log_level"`
	PuertoKernel          int     `json:"port_kernel"`
	IPKernel              string  `json:"ip_kernel"`
}

var ConfigGlobal Config

var MemoriaListo = make(chan struct{}) //canal para desbloquear el proceso inicial
// var IPCPU string
// var PuertoCPU int
var IPIO string
var PuertoIO int

/*
	type DispositivoIO struct {
		IP     string
		Puerto int
	}

var IOSRegistrados = make(map[string]DispositivoIO)

	func IORegistrado(nombre string) bool {
		_, ok := IOSRegistrados[nombre]
		return ok
	}
*/
type DispositivoIO struct {
	IP       string
	Puerto   int
	Nombre   string
	Semaforo chan struct{}
}

var IOSRegistrados = []DispositivoIO{}

type CPURegistrada struct {
	IP     string
	Puerto int
}

var CPUsConectadas = make(map[string]CPURegistrada) // key = ID tipo "CPU1", "CPU2"
var EstadoCPUs = make(map[string]chan struct{})     // clave = "ip:puerto"
