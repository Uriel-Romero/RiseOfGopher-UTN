package utils

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	//"tp-2025-1c-Con-fe-se-pasa-main/logger"
)

type FetchRequest struct {
	PID int `json:"pid"`
	PC  int `json:"pc"`
}

type FetchResponse struct {
	Instruccion string `json:"instruccion"` //  coincide con lo que manda Memoria
}

func FetchInstruction(pid int, pc int, memoriaURL string) (string, error) {

	fmt.Printf("[DEBUG FETCH] Llamando a %s/fetch con PID=%d, PC=%d\n", memoriaURL, pid, pc)

	reqBody := FetchRequest{PID: pid, PC: pc}
	bodyJson, err := json.Marshal(reqBody)
	if err != nil {
		return "", fmt.Errorf("error al serializar FetchRequest: %w", err)
	}

	resp, err := http.Post(memoriaURL+"/fetch", "application/json", bytes.NewBuffer(bodyJson))
	if err != nil {
		return "", fmt.Errorf("error al hacer POST a memoria: %w", err)
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", fmt.Errorf("error al leer respuesta de memoria: %w", err)
	}

	fmt.Println("Respuesta cruda de Memoria:", string(respBody)) // para debug

	var fetchResp FetchResponse

	fmt.Println("DEBUG - Respuesta cruda de memoria:", string(respBody))
	if err := json.Unmarshal(respBody, &fetchResp); err != nil {
		fmt.Printf("CHAU")
		return "", fmt.Errorf("error al parsear respuesta JSON: %w", err)
	}

	return fetchResp.Instruccion, nil
}
