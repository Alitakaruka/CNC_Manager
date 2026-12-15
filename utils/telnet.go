package main

import (
	"bufio"
	"fmt"
	"net"
	"os"
	"strconv"
	"time"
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
		// msgs := strings.Split("M486 S0\nM486 ALD_-_20mm_Calibration_Cube.STL_id_0_copy_0\nM486 S-1\nM73 P0 R23\nM201 X1500 Y1500 Z100 E2000\nM203 X200 Y200 Z4 E45\nM204 P1500 R3000 T2000\nM205 X15.00 Y15.00 Z0.40 E2.00\nM205 J0.010\nM106 S0", "\n")

		conn.Write([]byte("G28"))
		time.Sleep(time.Millisecond * 10)
		conn.Write([]byte("\n"))
		// for _, msg := range msgs {

		// 	conn.Write([]byte(msg + "\n"))
		// 	time.Sleep(time.Second)
		// }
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
