package main

import (
	"bufio"
	"fmt"
	"net"
	"os"
	"strconv"
)

func main() {
	if len(os.Args) < 2 {
		fmt.Println("Usage: go run main.go host:port")
		return
	}

	addr := os.Args[1]

	conn, err := net.Dial("tcp", addr)
	if err != nil {
		fmt.Println("Connection error:", err)
		return
	}
	defer conn.Close()

	fmt.Println("Connected to", addr)
	fmt.Println("Type messages and press Enter to send.")
	fmt.Println("Use \\n, \\r, \\t, \\\\, \\xNN for escape sequences.")
	fmt.Println("Type /quit to exit.")

	go func() {
		msg := []byte("G28\nG1 X10\n G1 Y20\n G1 Z10\n G28\n M115\n")
		conn.Write(msg)
	}()
	// Чтение входящих сообщений
	go func() {
		reader := bufio.NewReader(conn)

		for {
			data, err := reader.ReadBytes('\n')
			if err != nil {
				fmt.Println("\nConnection closed:", err)
				os.Exit(0)
			}

			fmt.Printf("[RECV] %q\n", string(data))
		}
	}()

	// Отправка сообщений
	scanner := bufio.NewScanner(os.Stdin)

	for {
		fmt.Print("> ")

		if !scanner.Scan() {
			break
		}

		input := scanner.Text()

		if input == "/quit" {
			break
		}

		// Преобразуем escape-последовательности
		message, err := strconv.Unquote(`"` + input + `"`)
		if err != nil {
			fmt.Println("Invalid escape sequence:", err)
			continue
		}

		_, err = conn.Write([]byte(message))
		if err != nil {
			fmt.Println("Send error:", err)
			break
		}

		fmt.Printf("[SENT] %q\n", message)
	}

	fmt.Println("Disconnected")
}
