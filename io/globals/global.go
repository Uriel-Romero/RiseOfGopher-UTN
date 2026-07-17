package globals

type Config struct {
	PuertoIO     int    `json:"puerto_io"`
	IpIO         string `json:"ip_io"`
	IPKernel     string `json:"ip_kernel"`
	PuertoKernel int    `json:"puerto_kernel"`
	LogLevel     string `json:"log_level"`
}
type PeticionIO struct {
	PID         int    `json:"pid"`
	Dispositivo string `json:"dispositivo"`
	Tiempo      int    `json:"tiempo"`
}

// Variable global
var ConfigGlobal *Config
var NombreDispositivo string
var PeticionActual PeticionIO

//var logger *log.Logger
