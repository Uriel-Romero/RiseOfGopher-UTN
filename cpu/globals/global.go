package globals

type Config struct {
	IPKernel       string `json:"ip_kernel"`
	PuertoKernel   int    `json:"puerto_kernel"`
	IPCPU          string `json:"ip_cpu"`
	PuertoCPU      int    `json:"puerto_cpu"`
	IPMemoria      string `json:"ip_memoria"`
	PuertoMemoria  int    `json:"puerto_memoria"`
	EntradasTLB    int    `json:"entradas_tlb"`
	ReemplazoTLB   string `json:"ReemplazoTLB"`
	CacheEntradas  int    `json:"cache_entradas"`
	CacheReemplazo string `json:"cache_reemplazo"`
	CacheDelay     int    `json:"cache_delay"`
	PageSize       int    `json:"page_size"`
	LogLevel       string `json:"log_level"`
}

type PCB struct {
	PID          int    `json:"pid"`
	PC           int    `json:"pc"`
	EstadoActual string `json:"estado"`
	TiempoUsado  string `json:"tiempo_usado"`
}

var PCBCPU *PCB

// Variable global
var ConfigCPU *Config
