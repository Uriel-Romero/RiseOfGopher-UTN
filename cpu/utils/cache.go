package utils

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"sync"

	"github.com/sisoputnfrba/tp-golang/cpu/globals"
	"github.com/sisoputnfrba/tp-golang/cpu/logger"
)

// EntradaCache representa una página en la caché de páginas.
type EntradaCache struct {
	PID          int    // Identificador del proceso al que pertenece
	NumeroPagina int    // Número de página lógica
	Marco        int    // Marco fisico
	Contenido    []byte // Contenido de la página
	Modificada   bool   // Bit de “dirty”: si se escribió, hay que hacer write-back
	Usada        bool   // Bit de uso para CLOCK / CLOCK-M
}

// CachePaginas es la estructura principal de la caché.
type CachePaginas struct {
	Entradas    []*EntradaCache // Slice con las entradas actuales
	Tamanio     int             // Máximo de entradas; 0 deshabilita la caché
	Reemplazo   string          // “CLOCK” o “CLOCK-M”
	indiceClock int             // Puntero para el algoritmo CLOCK
	mutex       sync.Mutex      // Para proteger accesos concurrentes
}

var CacheGlobal *CachePaginas

// NuevaCachePaginas crea e inicializa una caché.
// - tamanio: número máximo de páginas en caché (0 = deshabilitada).
// - algoritmo: “CLOCK” o “CLOCK-M”.
func NuevaCachePaginas(tamanio int, algoritmo string) *CachePaginas {
	return &CachePaginas{
		Entradas:    make([]*EntradaCache, 0, tamanio),
		Tamanio:     tamanio,
		Reemplazo:   algoritmo,
		indiceClock: 0,
	}
}

// Buscar intenta obtener la página pid/pagina de la caché.
// Si la encuentra, marca el bit Usada = true y la devuelve.
func (cache *CachePaginas) Buscar(pid, pagina int) (*EntradaCache, bool) {
	cache.mutex.Lock()
	defer cache.mutex.Unlock()
	if cache.Tamanio == 0 {
		return nil, false // caché deshabilitada
	}
	for _, e := range cache.Entradas {
		if e.PID == pid && e.NumeroPagina == pagina {
			e.Usada = true

			return e, true
		}
	}

	return nil, false
}

// Inserta una nueva página en la caché.
// Si está llena, llama a reemplazarEntrada.
// Inserta una nueva página en la caché.
// Si está llena, llama a reemplazarEntrada.
func (cache *CachePaginas) Agregar(pid, pagina, marco int, contenido []byte, esWrite bool) (*EntradaCache, bool) {
	cache.mutex.Lock()
	defer cache.mutex.Unlock()

	if cache.Tamanio == 0 {
		return nil, false // caché deshabilitada
	}

	// Crear contenido con tamaño de página siempre
	realContenido := make([]byte, globals.ConfigCPU.PageSize)

	// Si me pasaron contenido (por ejemplo desde Memoria), lo copio
	if contenido != nil {
		copy(realContenido, contenido)
	}

	nueva := &EntradaCache{
		PID:          pid,
		NumeroPagina: pagina,
		Marco:        marco,
		Contenido:    realContenido,
		Modificada:   esWrite,
		Usada:        true,
	}
	// Caso 1: hay espacio libre
	if len(cache.Entradas) < cache.Tamanio {
		cache.Entradas = append(cache.Entradas, nueva)
		logger.Logger.Info(fmt.Sprintf("PID: %d - Cache Add - Pagina: %d", pid, pagina))
		return nil, false
	}

	// Caso 2: reemplazo
	victima := cache.reemplazarEntrada(nueva)
	logger.Logger.Info(fmt.Sprintf("PID: %d - Cache Add - Pagina: %d", pid, pagina))
	return victima, true
}

// reemplazarEntrada aplica CLOCK o CLOCK-M según cache.Reemplazo.
func (cache *CachePaginas) reemplazarEntrada(nueva *EntradaCache) *EntradaCache {
	n := len(cache.Entradas)
	switch cache.Reemplazo {
	case "CLOCK":
		for {
			e := cache.Entradas[cache.indiceClock]
			if !e.Usada {
				cache.WriteBackSiNecesario(e)
				logger.Logger.Info(fmt.Sprintf("Reemplazo CLOCK - Página víctima: PID %d, Página %d", e.PID, e.NumeroPagina))
				victima := e
				cache.Entradas[cache.indiceClock] = nueva
				cache.avanzarClock(n)
				return victima
			}
			e.Usada = false
			cache.avanzarClock(n)
		}

	case "CLOCK-M":

		// ---------- Paso 1: Buscar (0,0)
		for i := 0; i < n; i++ {
			e := cache.Entradas[cache.indiceClock]
			if !e.Usada && !e.Modificada {
				logger.Logger.Info(fmt.Sprintf("Reemplazo CLOCK-M (0,0) - Página víctima: PID %d, Página %d", e.PID, e.NumeroPagina))
				victima := e
				cache.Entradas[cache.indiceClock] = nueva
				cache.avanzarClock(n)
				return victima
			}
			cache.avanzarClock(n)
		}

		// ---------- Paso 2: Buscar (0,1), marcando uso=0
		for i := 0; i < n; i++ {
			e := cache.Entradas[cache.indiceClock]
			if !e.Usada && e.Modificada {
				cache.WriteBackSiNecesario(e)
				logger.Logger.Info(fmt.Sprintf("Reemplazo CLOCK-M (0,1) - Página víctima: PID %d, Página %d", e.PID, e.NumeroPagina))
				victima := e
				cache.Entradas[cache.indiceClock] = nueva
				cache.avanzarClock(n)
				return victima
			}
			e.Usada = false // le baja el bit de uso
			cache.avanzarClock(n)
		}

		// ---------- Paso 3: Reintentar buscar (0,0)
		for i := 0; i < n; i++ {
			e := cache.Entradas[cache.indiceClock]
			if !e.Usada && !e.Modificada {
				logger.Logger.Info(fmt.Sprintf("Reemplazo CLOCK-M (0,0) - Página víctima: PID %d, Página %d", e.PID, e.NumeroPagina))
				victima := e
				cache.Entradas[cache.indiceClock] = nueva
				cache.avanzarClock(n)
				return victima
			}
			cache.avanzarClock(n)
		}

		// ---------- Paso 4: Reintentar buscar (0,1)
		for i := 0; i < n; i++ {
			e := cache.Entradas[cache.indiceClock]
			if !e.Usada && e.Modificada {
				cache.WriteBackSiNecesario(e)
				logger.Logger.Info(fmt.Sprintf("Reemplazo CLOCK-M (0,1) - Página víctima: PID %d, Página %d", e.PID, e.NumeroPagina))
				victima := e
				cache.Entradas[cache.indiceClock] = nueva
				cache.avanzarClock(n)
				return victima
			}
			cache.avanzarClock(n)
		}

		// Seguridad: si no encontró ninguna (no debería pasar), reemplaza en posición actual
		logger.Logger.Warn("CLOCK-M: No se encontró víctima, forzando reemplazo")
		victima := cache.Entradas[cache.indiceClock]
		cache.WriteBackSiNecesario(victima)
		cache.Entradas[cache.indiceClock] = nueva
		cache.avanzarClock(n)
		return victima
	}

	// Seguridad final
	panic("Algoritmo de reemplazo desconocido")
}

// avanzarClock mueve el puntero al siguiente índice, en forma circular.
func (cache *CachePaginas) avanzarClock(n int) {
	cache.indiceClock = (cache.indiceClock + 1) % n
}

// writeBackSiNecesario envía la página modificada a Memoria antes de reemplazarla.

func (cache *CachePaginas) WriteBackSiNecesario(e *EntradaCache) {
	if e.Modificada {
		direccionFisica := e.Marco * globals.ConfigCPU.PageSize

		// Eliminar padding de ceros al final
		contenidoReal := bytes.Trim(e.Contenido, "\x00")
		if len(contenidoReal) < globals.ConfigCPU.PageSize {
			padding := make([]byte, globals.ConfigCPU.PageSize-len(contenidoReal))
			for i := range padding {
				padding[i] = ' '
			}
			contenidoReal = append(contenidoReal, padding...)
		} else if len(contenidoReal) > globals.ConfigCPU.PageSize {
			contenidoReal = contenidoReal[:globals.ConfigCPU.PageSize]
		}

		body := map[string]interface{}{
			"pid":              e.PID,
			"direccion_fisica": direccionFisica,
			"contenido":        string(contenidoReal),
		}

		jsonData, _ := json.Marshal(body)
		url := fmt.Sprintf("http://%s:%d/actualizar_pagina", globals.ConfigCPU.IPMemoria, globals.ConfigCPU.PuertoMemoria)

		resp, err := http.Post(url, "application/json", bytes.NewBuffer(jsonData))
		if err != nil {
			logger.Logger.Error("Error en writeBack al escribir en memoria", "error", err)
			return
		}
		defer resp.Body.Close()

		logger.Logger.Info(fmt.Sprintf("PID: %d - Memory Update - Pagina: %d - Frame: %d", e.PID, e.NumeroPagina, e.Marco))
		e.Modificada = false
	}
}

// ELiminarProceso limpia todas las entradas de un PID dado
func (cache *CachePaginas) ELiminarProceso(pid int) {

	cache.mutex.Lock()
	defer cache.mutex.Unlock()

	var filtradas []*EntradaCache
	for _, e := range cache.Entradas {
		if e.PID == pid {
			cache.WriteBackSiNecesario(e)
			continue // no la copiamos
		}
		filtradas = append(filtradas, e)
	}
	cache.Entradas = filtradas

}
