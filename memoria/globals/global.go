package globals

/*type Config struct {
	PuertoMemoria int    `json:"puerto_memoria"`
	IPCPU         string `json:"ip_cpu"`
	PuertoCPU     int    `json:"puerto_cpu"`
	IPKernel      string `json:"ip_kernel"`
	PuertoKernel  int    `json:"puerto_kernel"`
}
*/
// Variable global
//var configmemoria *Config
var MemoriaListo = make(chan struct{})
