package main

import (
	"bytes"
	"compress/zlib"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"time"

	serial "go.bug.st/serial"
)

const (
	portName  = "/dev/ttyACM0"
	baudRate  = 250000
	chunkSize = 40
)

// Klipper CRC16-CCITT
func crc16(data []byte) uint16 {
	crc := uint16(0xffff)

	for _, b := range data {
		b ^= byte(crc)
		b ^= (b & 0x0f) << 4

		crc = (uint16(b) << 8) |
			(crc >> 8)

		crc ^= uint16(b >> 4)
		crc ^= uint16(b) << 3
	}

	return crc
}

func encodeVLQ(v int64) []byte {
	negative := v < 0

	if negative {
		v = -v
	}

	var groups []byte

	groups = append(groups, byte(v&0x7f))
	v >>= 7

	for v > 0x3f {
		groups = append(groups, byte(v&0x7f))
		v >>= 7
	}

	groups = append(groups, byte(v&0x3f))

	if negative {
		groups[len(groups)-1] |= 0x40
	}

	// Reverse groups
	out := make([]byte, len(groups))

	for i := range groups {
		out[i] = groups[len(groups)-1-i]

		if i < len(groups)-1 {
			out[i] |= 0x80
		}
	}

	return out
}

func decodeVLQ(data []byte, pos *int) (int64, error) {
	if *pos >= len(data) {
		return 0, io.ErrUnexpectedEOF
	}

	b := data[*pos]
	(*pos)++

	negative := b&0x40 != 0
	value := int64(b & 0x3f)

	for b&0x80 != 0 {
		if *pos >= len(data) {
			return 0, io.ErrUnexpectedEOF
		}

		b = data[*pos]
		(*pos)++

		value = (value << 7) | int64(b&0x7f)
	}

	if negative {
		value = -value
	}

	return value, nil
}

// Build Klipper message block
func makePacket(seq byte, content []byte) []byte {
	length := len(content) + 5

	packet := make([]byte, 0, length)

	packet = append(packet, byte(length))
	packet = append(packet, 0x10|(seq&0x0f))
	packet = append(packet, content...)

	crc := crc16(packet)

	// Klipper CRC: Big Endian
	packet = append(packet, byte(crc>>8))
	packet = append(packet, byte(crc))
	packet = append(packet, 0x7e)

	return packet
}

// Read and validate one Klipper packet
func readPacket(p serial.Port) ([]byte, error) {
	var first [1]byte

	for {
		_, err := io.ReadFull(p, first[:])
		if err != nil {
			return nil, err
		}

		// Optional leading sync byte
		if first[0] == 0x7e {
			continue
		}

		if first[0] < 5 || first[0] > 64 {
			fmt.Printf("Skipping invalid length: %02X\n", first[0])
			continue
		}

		break
	}

	packet := make([]byte, int(first[0]))
	packet[0] = first[0]

	_, err := io.ReadFull(p, packet[1:])
	if err != nil {
		return nil, err
	}

	if packet[len(packet)-1] != 0x7e {
		return nil, fmt.Errorf(
			"invalid sync: %02X, packet: % X",
			packet[len(packet)-1], packet,
		)
	}

	// CRC is stored in Big Endian
	got := uint16(packet[len(packet)-3])<<8 |
		uint16(packet[len(packet)-2])

	expected := crc16(packet[:len(packet)-3])

	if got != expected {
		return nil, fmt.Errorf(
			"CRC mismatch: got %04X expected %04X, packet: % X",
			got, expected, packet,
		)
	}

	return packet[2 : len(packet)-3], nil
}

// Send identify command and receive identify_response
func requestIdentify(
	p serial.Port,
	seq byte,
	offset int,
) ([]byte, error) {

	// identify command ID = 1
	content := []byte{1}

	content = append(content, encodeVLQ(int64(offset))...)
	content = append(content, encodeVLQ(chunkSize)...)

	packet := makePacket(seq, content)

	fmt.Printf("TX: % X\n", packet)

	_, err := p.Write(packet)
	if err != nil {
		return nil, err
	}

	for {
		response, err := readPacket(p)
		if err != nil {
			return nil, err
		}

		fmt.Printf("RX: % X\n", response)

		// ACK has empty content
		if len(response) == 0 {
			fmt.Println("ACK received")
			continue
		}

		pos := 0

		// identify_response ID = 0
		id, err := decodeVLQ(response, &pos)
		if err != nil {
			continue
		}

		if id != 0 {
			fmt.Printf("Unknown response ID: %d\n", id)
			continue
		}

		respOffset, err := decodeVLQ(response, &pos)
		if err != nil {
			return nil, err
		}

		// Dynamic string length is VLQ encoded
		dataLen, err := decodeVLQ(response, &pos)
		if err != nil {
			return nil, err
		}

		if dataLen < 0 || dataLen > int64(len(response)-pos) {
			return nil, fmt.Errorf(
				"invalid data length: %d", dataLen,
			)
		}

		if respOffset != int64(offset) {
			return nil, fmt.Errorf(
				"offset mismatch: got %d expected %d",
				respOffset, offset,
			)
		}

		data := response[pos : pos+int(dataLen)]
	
		return data, nil
	}
}

func main() {
	ports, err := serial.GetPortsList()
	if err != nil {
		panic(err)
	}

	fmt.Printf("Available ports: %v\n", ports)

	mode := &serial.Mode{
		BaudRate: baudRate,
		DataBits: 8,
		Parity:   serial.NoParity,
		StopBits: serial.OneStopBit,
	}

	port, err := serial.Open(portName, mode)
	if err != nil {
		panic(err)
	}
	defer port.Close()

	port.SetReadTimeout(3 * time.Second)

	fmt.Println("Connected:", portName)

	var dictionary []byte
	var seq byte

	for {
		offset := len(dictionary)

		fmt.Printf(
			"\nRequest identify offset=%d\n",
			offset,
		)

		data, err := requestIdentify(
			port,
			seq,
			offset,
		)
		if err != nil {
			panic(err)
		}

		seq = (seq + 1) & 0x0f

		fmt.Printf("Received %d bytes\n", len(data))

		// Empty data means dictionary download completed
		if len(data) == 0 {
			break
		}

		dictionary = append(dictionary, data...)

		fmt.Printf(
			"Total dictionary: %d bytes\n",
			len(dictionary),
		)
	}

	fmt.Println("\nDecompressing dictionary...")

	reader, err := zlib.NewReader(
		bytes.NewReader(dictionary),
	)
	if err != nil {
		panic(err)
	}

	jsonData, err := io.ReadAll(reader)
	if err != nil {
		panic(err)
	}

	reader.Close()

	var parsed any

	if err := json.Unmarshal(jsonData, &parsed); err != nil {
		panic(err)
	}

	err = os.WriteFile(
		"klipper_dictionary.json",
		jsonData,
		0644,
	)
	if err != nil {
		panic(err)
	}

	fmt.Println("\nSUCCESS!")
	fmt.Println("Dictionary saved!")
	fmt.Printf("Compressed size: %d bytes\n", len(dictionary))
	fmt.Printf("JSON size: %d bytes\n", len(jsonData))
	fmt.Println("\nDictionary:")
	fmt.Println(string(jsonData))
}
