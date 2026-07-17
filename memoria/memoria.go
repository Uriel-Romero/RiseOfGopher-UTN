package main

import (
	"fmt"
	"log"
	"net/http"
	"os"

	"github.com/sisoputnfrba/tp-golang/memoria/utils"
)

func main() {
	// Cargar configuración
	err := utils.CargarConfig("memoria/config.json")
	if err != nil {
		log.Fatalf("Error al cargar configuración: %v", err)
	}

	// Iniciar logger
	utils.InitLogger(utils.GetConfig().LogLevel)
	//Crear archivo spawpfile.bin
	file, err := os.Create(utils.GetConfig().SwapfilePath)
	if err != nil {
		log.Fatalf("No se pudo crear el swapfile: %v", err)
	}
	file.Close()

	// Inicializar Memoria principal
	utils.EspacioUsuario = make([]byte, utils.GetConfig().TamanioMemoria)
	fmt.Printf("Memoria principal inicializada con %d bytes\n", utils.GetConfig().TamanioMemoria)

	log.Println(" Memoria escuchando en puerto 8002...")

	// Registrar endpoints
	http.HandleFunc("/init", utils.HandlerInit)
	http.HandleFunc("/fetch", utils.HandlerFetch)
	http.HandleFunc("/handshake", utils.HandlerHandshake)
	http.HandleFunc("/puedo_almacenar", utils.HandlerPuedoAlmacenar)
	http.HandleFunc("/lectura", utils.HandlerLectura)
	http.HandleFunc("/escritura", utils.HandlerEscritura)
	http.HandleFunc("/finalizar", utils.HandlerFinalizar)
	http.HandleFunc("/suspender", utils.HandlerSuspender)
	http.HandleFunc("/restaurar", utils.HandlerRestaurar)
	http.HandleFunc("/DUMP_MEMORY", utils.HandlerDumpProceso)
	http.HandleFunc("/traducir", utils.HandlerTraducir)
	http.HandleFunc("/pagina_completa", utils.HandlerObtenerPaginaCompleta)
	http.HandleFunc("/actualizar_pagina", utils.HandlerActualizarPaginaCompleta)

	// Iniciar servidor HTTP
	fmt.Println("Memoria escuchando en puerto 8002...")
	err = http.ListenAndServe(":8002", nil)
	if err != nil {
		log.Printf("No se pudo iniciar el servidor: %v", err)
		log.Fatal("No se pudo iniciar el servidor Memoria:", err)
	}
}
