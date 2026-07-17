package utils

import (
	"container/list"
	"fmt"
	"sync"

	"time"

	"github.com/sisoputnfrba/tp-golang/cpu/logger"
)

type EntradaTLB struct {
	PID             int
	Pagina          int
	Marco           int
	DireccionLogica int
	UltimoUso       time.Time
}

type TLB struct {
	entradas  *list.List
	capacidad int
	reemplazo string
	mutex     sync.Mutex
}

var TLBGlobal *TLB

// Inicializa la TLB con una capacidad máxima y con una cantidad fija de entradas
func InitTLB(capacidad int, reemplazo string) {
	TLBGlobal = &TLB{
		entradas:  list.New(),
		capacidad: capacidad,
		reemplazo: reemplazo,
	}
}

// Buscar en la TLB una página, devuelve el marco o -1 si no se encuentra
func (t *TLB) Buscar(pid int, pagina int) (int, bool) {
	t.mutex.Lock()
	defer t.mutex.Unlock()

	for e := t.entradas.Front(); e != nil; e = e.Next() {
		entrada := e.Value.(EntradaTLB)
		if entrada.PID == pid && entrada.Pagina == pagina {
			if t.reemplazo == "LRU" {
				// Reordenar: eliminar entrada vieja y agregar actualizada al final
				entrada.UltimoUso = time.Now()
				e.Value = entrada
			}

			logger.Logger.Info(fmt.Sprintf("TLB HIT - Marco encontrado: %d", entrada.Marco))
			return entrada.Marco, true
		}
	}

	return -1, false
}

// Agrega una nueva entrada (o reemplaza si la TLB está llena)
func (t *TLB) Agregar(pid int, pagina int, marco int) {
	t.mutex.Lock()
	defer t.mutex.Unlock()

	nueva := EntradaTLB{
		PID:       pid,
		Pagina:    pagina,
		Marco:     marco,
		UltimoUso: time.Now(),
	}

	// Limpiar cualquier entrada duplicada existente
	for e := t.entradas.Front(); e != nil; {
		next := e.Next()
		entrada := e.Value.(EntradaTLB)
		if entrada.PID == pid && entrada.Pagina == pagina {
			t.entradas.Remove(e)
		}
		e = next
	}

	logger.Logger.Debug(fmt.Sprintf("TLB Estado - Cantidad actual: %d / Capacidad: %d", t.entradas.Len(), t.capacidad))

	if t.entradas.Len() >= t.capacidad {
		var victima *list.Element

		logger.Logger.Debug("TLB llena - Se procede a buscar víctima para reemplazo")
		switch t.reemplazo {
		case "FIFO":
			victima = t.entradas.Front()
		case "LRU":
			var menosUsado time.Time
			for e := t.entradas.Front(); e != nil; e = e.Next() {
				entrada := e.Value.(EntradaTLB)
				if victima == nil || entrada.UltimoUso.Before(menosUsado) {
					victima = e
					menosUsado = entrada.UltimoUso
				}
			}
		default:
			logger.Logger.Warn(fmt.Sprintf("Algoritmo de reemplazo inválido: %s", t.reemplazo))
		}

		if victima != nil {
			v := victima.Value.(EntradaTLB)
			t.entradas.Remove(victima)
			logger.Logger.Debug(fmt.Sprintf("TLB REPLACE - PID: %d - Página %d reemplazada por Página %d (Algoritmo: %s)", v.PID, v.Pagina, pagina, t.reemplazo))
		} else {
			logger.Logger.Error("TLB REPLACE - No se encontró víctima para reemplazo. Esto no debería pasar.")
		}
	}

	t.entradas.PushBack(nueva)

}

func (t *TLB) LimpiarPorPID(pid int) {
	t.mutex.Lock()
	defer t.mutex.Unlock()

	for e := t.entradas.Front(); e != nil; {
		next := e.Next()
		entrada := e.Value.(EntradaTLB)
		if entrada.PID == pid {
			logger.Logger.Info(fmt.Sprintf("TLB CLEAR - Removida entrada PID: %d Página: %d", entrada.PID, entrada.Pagina))
			t.entradas.Remove(e)
		}
		e = next
	}
}
