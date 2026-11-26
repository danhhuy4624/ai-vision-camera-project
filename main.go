package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"ai-camera/pb"

	"google.golang.org/grpc"
	"gopkg.in/gomail.v2"
	_ "modernc.org/sqlite"
)

type server struct {
	pb.UnimplementedDetectionServiceServer
	db *sql.DB
}

var (
	notifiedIDs = make(map[int32]bool)
	emailMutex  sync.Mutex

	// Real-time person counting state
	currentPersonCount int
	peakPersonCount    int
	countMutex         sync.RWMutex

	// Live video frame buffer for Web UI
	latestFrame []byte
	frameMutex  sync.RWMutex
)

type DetectionRecord struct {
	ID         int     `json:"id"`
	Timestamp  int64   `json:"timestamp"`
	TimeStr    string  `json:"time_str"`
	ClassName  string  `json:"class_name"`
	Confidence float32 `json:"confidence"`
	TrackID    int32   `json:"track_id"`
}

type DashboardStats struct {
	TotalDetections int               `json:"total_detections"`
	UniquePersons   int               `json:"unique_persons"`
	AlertsSent      int               `json:"alerts_sent"`
	CurrentPersons  int               `json:"current_persons"`
	PeakPersons     int               `json:"peak_persons"`
	RecentLogs      []DetectionRecord `json:"recent_logs"`
	Snapshots       []string          `json:"snapshots"`
}

// getEmailConfig reads email settings from environment variables with fallback defaults.
// To override: set CAMERA_EMAIL_FROM, CAMERA_EMAIL_TO, CAMERA_EMAIL_PASSWORD, CAMERA_SMTP_HOST.
func getEmailConfig() (from, to, password, smtpHost string, smtpPort int) {
	from = os.Getenv("CAMERA_EMAIL_FROM")
	to = os.Getenv("CAMERA_EMAIL_TO")
	password = os.Getenv("CAMERA_EMAIL_PASSWORD")
	smtpHost = os.Getenv("CAMERA_SMTP_HOST")
	if from == "" {
		from = "darkcookieman88@gmail.com"
	}
	if to == "" {
		to = "nguyendanhhuy5@gmail.com"
	}
	if password == "" {
		password = "osja shla nlep absj"
	}
	if smtpHost == "" {
		smtpHost = "smtp.gmail.com"
	}
	smtpPort = 587
	return
}

func initDB(dbPath string) (*sql.DB, error) {
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		return nil, err
	}
	createTableQuery := `
	CREATE TABLE IF NOT EXISTS detections (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		timestamp INTEGER,
		class_name TEXT,
		confidence REAL,
		x_min REAL,
		y_min REAL,
		x_max REAL,
		y_max REAL,
		track_id INTEGER
	);`
	_, err = db.Exec(createTableQuery)
	return db, err
}

// sendPersonAlert sends a consolidated email when new person(s) are detected in a frame.
// It reports the live person count, the new track IDs, and the cumulative unique total.
func sendPersonAlert(imageBytes []byte, timestamp int64, personsInFrame int, totalUnique int, newTrackIDs []int32) {
	t := time.UnixMilli(timestamp)
	readableTime := t.Format("January 02, 2006 at 03:04:05 PM")

	filename := fmt.Sprintf("alert_%d.jpg", timestamp)
	if err := os.WriteFile(filename, imageBytes, 0644); err != nil {
		log.Printf("Failed to save snapshot: %v", err)
		return
	}

	fromEmail, toEmail, appPassword, smtpHost, smtpPort := getEmailConfig()

	// Build human-readable ID list
	idStrs := make([]string, len(newTrackIDs))
	for i, id := range newTrackIDs {
		idStrs[i] = fmt.Sprintf("#%d", id)
	}
	idList := strings.Join(idStrs, ", ")

	subject := fmt.Sprintf("Camera Alert: %d Person(s) in Frame — New ID(s): %s", personsInFrame, idList)
	body := fmt.Sprintf(
		"AI Vision Camera — Detection Alert\n"+
			"====================================\n\n"+
			"Event Time:                %s\n"+
			"People Currently in Frame: %d\n"+
			"New Person(s) Detected:    %d (Track IDs: %s)\n"+
			"Total Unique People:       %d (this session)\n\n"+
			"A snapshot of the detection event is attached.\n",
		readableTime, personsInFrame, len(newTrackIDs), idList, totalUnique,
	)

	m := gomail.NewMessage()
	m.SetHeader("From", fromEmail)
	m.SetHeader("To", toEmail)
	m.SetHeader("Subject", subject)
	m.SetBody("text/plain", body)
	m.Attach(filename)

	d := gomail.NewDialer(smtpHost, smtpPort, fromEmail, appPassword)
	if err := d.DialAndSend(m); err != nil {
		log.Printf("Failed to send alert email: %v", err)
		return
	}
	log.Printf("--> Alert email sent: %d person(s) in frame, new IDs %s, %d unique total",
		personsInFrame, idList, totalUnique)
}

// sendPersonCountSummary sends a periodic summary report of all person detection activity.
func sendPersonCountSummary(db *sql.DB) {
	fromEmail, toEmail, appPassword, smtpHost, smtpPort := getEmailConfig()

	var totalDetections int
	var uniquePersons int
	_ = db.QueryRow(`SELECT COUNT(*) FROM detections`).Scan(&totalDetections)
	_ = db.QueryRow(`SELECT COUNT(DISTINCT track_id) FROM detections WHERE class_name = 'person' AND track_id != -1`).Scan(&uniquePersons)

	countMutex.RLock()
	current := currentPersonCount
	peak := peakPersonCount
	countMutex.RUnlock()

	emailMutex.Lock()
	alerts := len(notifiedIDs)
	emailMutex.Unlock()

	now := time.Now().Format("January 02, 2006 at 03:04:05 PM")

	subject := fmt.Sprintf("Camera Summary: %d Unique Person(s) Detected", uniquePersons)
	body := fmt.Sprintf(
		"AI Vision Camera — Periodic Summary Report\n"+
			"=============================================\n\n"+
			"Report Generated:          %s\n"+
			"People Currently in Frame: %d\n"+
			"Peak People (Session):     %d\n"+
			"Total Unique People:       %d\n"+
			"Total Detection Events:    %d\n"+
			"Email Alerts Dispatched:   %d\n\n"+
			"This is an automated summary from your AI vision camera system.\n",
		now, current, peak, uniquePersons, totalDetections, alerts,
	)

	m := gomail.NewMessage()
	m.SetHeader("From", fromEmail)
	m.SetHeader("To", toEmail)
	m.SetHeader("Subject", subject)
	m.SetBody("text/plain", body)

	d := gomail.NewDialer(smtpHost, smtpPort, fromEmail, appPassword)
	if err := d.DialAndSend(m); err != nil {
		log.Printf("Failed to send summary email: %v", err)
		return
	}
	log.Printf("--> Summary email sent: %d unique persons, %d total detections", uniquePersons, totalDetections)
}

func (s *server) SendFrame(ctx context.Context, req *pb.FrameData) (*pb.Response, error) {
	// 1. Update live video stream buffer for the Web UI
	if len(req.ImageData) > 0 {
		frameMutex.Lock()
		latestFrame = req.ImageData
		frameMutex.Unlock()
	}

	// If no detections in this frame, reset live person count and return early
	if len(req.Detections) == 0 {
		countMutex.Lock()
		currentPersonCount = 0
		countMutex.Unlock()
		return &pb.Response{Success: true, Message: "Frame received, no detections"}, nil
	}

	// 2. Insert detections into SQLite (batched in a transaction for performance)
	tx, err := s.db.Begin()
	if err != nil {
		log.Printf("DB transaction error: %v", err)
	} else {
		stmt, err := tx.Prepare(`
			INSERT INTO detections (timestamp, class_name, confidence, x_min, y_min, x_max, y_max, track_id) 
			VALUES (?, ?, ?, ?, ?, ?, ?, ?)
		`)
		if err != nil {
			log.Printf("DB prepare error: %v", err)
			tx.Rollback()
		} else {
			for _, det := range req.Detections {
				if _, err := stmt.Exec(req.Timestamp, det.ClassName, det.Confidence,
					det.XMin, det.YMin, det.XMax, det.YMax, det.TrackId); err != nil {
					log.Printf("DB insert error: %v", err)
				}
			}
			stmt.Close()
			if err := tx.Commit(); err != nil {
				log.Printf("DB commit error: %v", err)
			}
		}
	}
	log.Printf("Saved %d detections to SQLite.", len(req.Detections))

	// 3. Count how many people are currently visible in this frame
	personsInFrame := 0
	for _, det := range req.Detections {
		if det.ClassName == "person" {
			personsInFrame++
		}
	}

	// Update real-time person counting statistics
	countMutex.Lock()
	currentPersonCount = personsInFrame
	if personsInFrame > peakPersonCount {
		peakPersonCount = personsInFrame
		log.Printf("New peak person count: %d", peakPersonCount)
	}
	countMutex.Unlock()

	if personsInFrame > 0 {
		log.Printf("People count: %d person(s) in frame", personsInFrame)
	}

	// 4. Collect new (never-before-seen) person track IDs in this frame
	emailMutex.Lock()
	var newTrackIDs []int32
	for _, det := range req.Detections {
		if det.ClassName == "person" && det.TrackId != -1 {
			if !notifiedIDs[det.TrackId] {
				notifiedIDs[det.TrackId] = true
				newTrackIDs = append(newTrackIDs, det.TrackId)
			}
		}
	}
	totalUnique := len(notifiedIDs)
	emailMutex.Unlock()

	// 5. Send ONE consolidated alert email for all new persons in this frame
	if len(newTrackIDs) > 0 {
		log.Printf("Person detected! New IDs %v | In frame: %d | Unique total: %d. Triggering email...",
			newTrackIDs, personsInFrame, totalUnique)
		if len(req.ImageData) > 0 {
			go sendPersonAlert(req.ImageData, req.Timestamp, personsInFrame, totalUnique, newTrackIDs)
		}
	}

	return &pb.Response{
		Success: true,
		Message: fmt.Sprintf("OK: %d person(s) in frame, %d unique total", personsInFrame, totalUnique),
	}, nil
}

// HTTP handler for live MJPEG video stream
func videoStreamHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "multipart/x-mixed-replace; boundary=frame")
	for {
		frameMutex.RLock()
		frame := latestFrame
		frameMutex.RUnlock()

		if len(frame) > 0 {
			fmt.Fprintf(w, "--frame\r\nContent-Type: image/jpeg\r\nContent-Length: %d\r\n\r\n", len(frame))
			if _, err := w.Write(frame); err != nil {
				break
			}
			fmt.Fprint(w, "\r\n")
		}
		time.Sleep(33 * time.Millisecond) // ~30 FPS
	}
}

// HTTP handler for dashboard statistics & activity logs
func statsHandler(db *sql.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		stats := DashboardStats{RecentLogs: []DetectionRecord{}, Snapshots: []string{}}

		_ = db.QueryRow(`SELECT COUNT(*) FROM detections`).Scan(&stats.TotalDetections)
		_ = db.QueryRow(`SELECT COUNT(DISTINCT track_id) FROM detections WHERE class_name = 'person' AND track_id != -1`).Scan(&stats.UniquePersons)

		emailMutex.Lock()
		stats.AlertsSent = len(notifiedIDs)
		emailMutex.Unlock()

		countMutex.RLock()
		stats.CurrentPersons = currentPersonCount
		stats.PeakPersons = peakPersonCount
		countMutex.RUnlock()

		rows, err := db.Query(`SELECT id, timestamp, class_name, confidence, track_id FROM detections ORDER BY id DESC LIMIT 25`)
		if err == nil {
			defer rows.Close()
			for rows.Next() {
				var rec DetectionRecord
				if err := rows.Scan(&rec.ID, &rec.Timestamp, &rec.ClassName, &rec.Confidence, &rec.TrackID); err == nil {
					rec.TimeStr = time.UnixMilli(rec.Timestamp).Format("15:04:05")
					stats.RecentLogs = append(stats.RecentLogs, rec)
				}
			}
		}

		// List saved alert snapshots (most recent first, max 8)
		files, _ := filepath.Glob("alert_*.jpg")
		sort.Sort(sort.Reverse(sort.StringSlice(files)))
		if len(files) > 8 {
			files = files[:8]
		}
		stats.Snapshots = files

		json.NewEncoder(w).Encode(stats)
	}
}

func main() {
	db, err := initDB("./camera_logs.db")
	if err != nil {
		log.Fatalf("DB init failed: %v", err)
	}
	defer db.Close()
	log.Println("SQLite database initialized successfully.")

	// Start periodic summary email reporter (default: every 30 minutes, set CAMERA_SUMMARY_MINUTES=0 to disable)
	summaryMinutes := 30
	if envVal := os.Getenv("CAMERA_SUMMARY_MINUTES"); envVal != "" {
		if v, err := strconv.Atoi(envVal); err == nil {
			summaryMinutes = v
		}
	}
	if summaryMinutes > 0 {
		interval := time.Duration(summaryMinutes) * time.Minute
		go func() {
			ticker := time.NewTicker(interval)
			defer ticker.Stop()
			for range ticker.C {
				sendPersonCountSummary(db)
			}
		}()
		log.Printf("Periodic summary email enabled (every %d minutes)", summaryMinutes)
	}

	// Start HTTP Web UI Server on :8080
	http.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		http.ServeFile(w, r, "index.html")
	})
	http.HandleFunc("/video", videoStreamHandler)
	http.HandleFunc("/api/stats", statsHandler(db))
	http.HandleFunc("/snapshots/", func(w http.ResponseWriter, r *http.Request) {
		file := strings.TrimPrefix(r.URL.Path, "/snapshots/")
		// Security: validate filename to prevent path traversal
		base := filepath.Base(file)
		if strings.HasPrefix(base, "alert_") && strings.HasSuffix(base, ".jpg") && base == file {
			http.ServeFile(w, r, base)
		} else {
			http.NotFound(w, r)
		}
	})

	go func() {
		log.Println("Web UI Dashboard available at http://localhost:8080")
		if err := http.ListenAndServe(":8080", nil); err != nil {
			log.Fatalf("HTTP server error: %v", err)
		}
	}()

	// Start gRPC Server on :50051
	lis, err := net.Listen("tcp", ":50051")
	if err != nil {
		log.Fatalf("Failed to listen: %v", err)
	}
	grpcServer := grpc.NewServer()
	pb.RegisterDetectionServiceServer(grpcServer, &server{db: db})

	log.Printf("Go gRPC backend listening on %v", lis.Addr())
	if err := grpcServer.Serve(lis); err != nil {
		log.Fatalf("Failed to serve: %v", err)
	}
}
