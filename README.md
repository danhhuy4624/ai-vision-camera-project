# AI Vision Camera Project

A real-time person detection and alerting system for a webcam. A Python client detects and tracks people with YOLOv8, then streams every frame over gRPC to a Go server. The server records detections in SQLite, shows a live web dashboard, and emails you a snapshot when a new person appears.

Everything except the email runs on your own computer.

## Contents

- [Features](#features)
- [How it works](#how-it-works)
- [Requirements](#requirements)
- [Installation](#installation)
- [Configuration](#configuration)
- [Usage](#usage)
- [Project structure](#project-structure)
- [HTTP endpoints](#http-endpoints)
- [Changing the gRPC message format](#changing-the-grpc-message-format)
- [Troubleshooting](#troubleshooting)
- [Security and privacy](#security-and-privacy)

## Features

- **Object detection:** YOLOv8 nano (`yolov8n.pt`, included) finds people and other common objects with at least 50% confidence.
- **Person tracking:** each tracked object gets an ID, so one person standing in view is not counted again on every frame.
- **People counts:** current, peak, and unique people.
- **Live dashboard:** video, counts, recent detections, and alert snapshots at `http://localhost:8080`.
- **Email alerts:** one email with a snapshot when one or more new person IDs appear.
- **Summary emails:** a periodic activity report, every 30 minutes by default.
- **Detection history:** every detection is saved to a local SQLite database.

## How it works

```mermaid
flowchart LR
    cam[Webcam] --> py["detect.py<br/>YOLOv8 detection and tracking"]
    py -->|"gRPC :50051<br/>detections + JPEG"| go["main.go<br/>Go server"]
    go --> db[("camera_logs.db")]
    go --> web["Web dashboard :8080"]
    go --> mail["Email alerts and summaries"]
```

1. **Capture:** `detect.py` reads 640x480 frames from the default webcam with OpenCV.
2. **Detect and track:** YOLOv8 finds objects in each frame and assigns tracking IDs.
3. **Annotate:** the client draws boxes, labels, people counts, and the frame rate on the frame.
4. **Stream:** the client sends the detections and the annotated JPEG to the Go server over gRPC.
5. **Store and alert:** the server saves the detections. If it sees a new person ID, it saves an `alert_<timestamp>.jpg` snapshot and emails it in the background.
6. **Display:** the dashboard shows the latest frames and refreshes its statistics every second.

| Part | Technology |
| --- | --- |
| Detection client | Python, OpenCV, PyTorch, Ultralytics YOLOv8 |
| Communication | gRPC and Protocol Buffers |
| Server | Go |
| Storage | SQLite (no separate database to install) |
| Email | SMTP through gomail |
| Dashboard | HTML, JavaScript, Tailwind CSS (loaded from a CDN) |

## Requirements

- **Windows**, with PowerShell. For macOS or Linux, see the [one-line change](#macos-and-linux) below.
- **[Python](https://www.python.org/downloads/) 3.11 or newer**
- **[Go](https://go.dev/dl/) 1.27 or newer**
- **[Git](https://git-scm.com/downloads)**
- **A webcam**
- **Several GB of free disk space** for PyTorch and the other Python packages
- **An email account with SMTP access** if you want alerts. The steps below use Gmail.

A GPU is not required.

## Installation

### 1. Download the project

```powershell
git clone https://github.com/danhhuy4624/ai-vision-camera-project.git
cd ai-vision-camera-project
```

### 2. Create and activate the Python environment

```powershell
. .\start_venv.ps1
```

Keep the leading dot and space. They apply the activation to your current terminal. The script creates a virtual environment named `ai-cam` the first time, and `(ai-cam)` then appears in your prompt.

If PowerShell says that running scripts is disabled, allow them for this terminal only, then try again:

```powershell
Set-ExecutionPolicy -Scope Process -ExecutionPolicy Bypass
```

### 3. Install the Python packages

```powershell
python -m pip install --upgrade ultralytics opencv-python grpcio protobuf lap
```

This also installs PyTorch, so the download is large. Check that OpenCV works:

```powershell
python pycheck.py
```

It should print a version number.

### 4. Download the Go packages

```powershell
go mod download
```

### macOS and Linux

Create the environment with these commands instead of `start_venv.ps1`:

```bash
python3 -m venv ai-cam
source ai-cam/bin/activate
```

`detect.py` opens the camera with DirectShow, which exists only on Windows. Change this line:

```python
cap = cv2.VideoCapture(0, cv2.CAP_DSHOW)
```

to:

```python
cap = cv2.VideoCapture(0)
```

The other steps are the same.

## Configuration

The server reads its settings from environment variables.

| Variable | Purpose | Default |
| --- | --- | --- |
| `CAMERA_EMAIL_FROM` | Sender address, also used as the SMTP login | Built-in address |
| `CAMERA_EMAIL_TO` | Address that receives alerts and summaries | Built-in address |
| `CAMERA_EMAIL_PASSWORD` | SMTP password or app password | Built-in value |
| `CAMERA_SMTP_HOST` | SMTP server (port 587 is always used) | `smtp.gmail.com` |
| `CAMERA_SUMMARY_MINUTES` | Minutes between summary emails; `0` turns them off | `30` |

> [!IMPORTANT]
> Set all three `CAMERA_EMAIL_*` variables before you start the server. Otherwise it uses the built-in addresses, and your camera snapshots could be sent to someone else.

### Set up Gmail

1. Turn on [2-Step Verification](https://myaccount.google.com/signinoptions/twosv) for the sending account.
2. Create an [app password](https://myaccount.google.com/apppasswords). Your normal Gmail password will not work.
3. In the terminal where you will run the server, set your values:

```powershell
$env:CAMERA_EMAIL_FROM = "sender@gmail.com"
$env:CAMERA_EMAIL_TO = "recipient@example.com"
$env:CAMERA_EMAIL_PASSWORD = "your-app-password"
```

On macOS or Linux, use `export CAMERA_EMAIL_FROM="sender@gmail.com"` and so on.

These values last until you close the terminal. Never commit a real password to the repository.

## Usage

You need two terminals, both open in the project folder. Start the server first.

### 1. Start the Go server (terminal 1)

Set the [email variables](#set-up-gmail) in this terminal, then run:

```powershell
go run main.go
```

The first run takes longer while Go compiles the packages. The server is ready when you see:

```text
SQLite database initialized successfully.
Periodic summary email enabled (every 30 minutes)
Web UI Dashboard available at http://localhost:8080
Go gRPC backend listening on [::]:50051
```

### 2. Start the camera client (terminal 2)

```powershell
. .\start_venv.ps1
python detect.py
```

You should see:

```text
Loading YOLOv8 model for tracking...
Streaming to Go Web UI at http://localhost:8080. Press Ctrl+C in terminal to stop.
```

No separate video window opens. The video appears in the dashboard.

### 3. Open the dashboard

Go to [http://localhost:8080](http://localhost:8080).

| Section | What it shows |
| --- | --- |
| Live Person Count | People in the latest frame |
| Unique Persons Tracked | Different person IDs in the whole database |
| Peak Persons | Most people in one frame since the server started |
| Total Detections Logged | All saved detections, including objects that are not people |
| Email Alerts Dispatched | Person IDs that triggered an alert, even if the email failed |
| Live Camera Stream | Annotated video from the camera |
| Recorded Activity Log | The 25 newest detections |
| Captured Intrusion Snapshots | The 8 newest alert images |

### 4. Test an alert

1. Step into view so the camera can see your head and shoulders.
2. Check that a green box labeled `person` appears around you in the dashboard. Other objects get a different color.
3. Look for lines like these in terminal 1:

```text
Saved 1 detections to SQLite.
People count: 1 person(s) in frame
Person detected! New IDs [1] | In frame: 1 | Unique total: 1. Triggering email...
--> Alert email sent: 1 person(s) in frame, new IDs #1, 1 unique total
```

4. Check the recipient's inbox, and the spam folder, for the email with the snapshot.

### 5. Stop the system

Press `Ctrl+C` in each terminal.

### Saved data

The server writes these files to the project folder:

- `camera_logs.db`: the detection history. A row is added for every detected object in every frame, so it grows steadily.
- `alert_<timestamp>.jpg`: one image per alert.

To start fresh, stop the server and delete these files.

## Project structure

| File | Purpose |
| --- | --- |
| `detect.py` | Main camera client: detection, tracking, and streaming |
| `client.py` | Older, simpler client that shows a local OpenCV window. It sends no video or tracking IDs, so the dashboard video and email alerts need `detect.py` |
| `main.go` | gRPC server, database, email, and web server |
| `index.html` | Web dashboard |
| `detection.proto` | Definition of the gRPC service and messages |
| `detection_pb2.py`, `detection_pb2_grpc.py` | Generated Python gRPC code |
| `pb/` | Generated Go gRPC code |
| `yolov8n.pt` | YOLOv8 nano model weights |
| `start_venv.ps1` | Creates and activates the Python environment on Windows |
| `pycheck.py` | Prints the installed OpenCV version |

## HTTP endpoints

| Path | Returns |
| --- | --- |
| `/` | The dashboard |
| `/video` | Live MJPEG video |
| `/api/stats` | Statistics, recent detections, and snapshot names as JSON |
| `/snapshots/<filename>` | A saved alert image |

## Changing the gRPC message format

You need this only if you edit `detection.proto`. Regenerate the code for both languages afterward.

Install the generators. Make sure Go's `bin` folder (usually `~/go/bin`) is on your `PATH`:

```powershell
python -m pip install grpcio-tools
go install google.golang.org/protobuf/cmd/protoc-gen-go@latest
go install google.golang.org/grpc/cmd/protoc-gen-go-grpc@latest
```

Then run:

```powershell
python -m grpc_tools.protoc -I. --python_out=. --grpc_python_out=. --go_out=. --go-grpc_out=. detection.proto
```

## Troubleshooting

| Problem | What to do |
| --- | --- |
| `detect.py` exits right after the "Streaming to" message | The camera could not be read. Close other apps that use it and check the camera privacy settings. For a second camera, change the `0` in `cv2.VideoCapture(0, ...)` to `1`. On macOS or Linux, make the [change above](#macos-and-linux). |
| Dashboard opens but has no video | Check that `detect.py` is running. It hides connection errors, so also check that the server is running. |
| Dashboard has no styling | The page loads Tailwind CSS from the internet. Check your connection. |
| `404 page not found` at `http://localhost:8080` | Start the server from the project folder, where `index.html` is. |
| `Failed to send alert email` | Check the email variables in the server's terminal, use an app password, and make sure port 587 is not blocked. |
| No email the second time you run `detect.py` | IDs can start again from 1, and the server alerts only once per ID. Restart the Go server too. |
| The same person triggers another alert | The tracker can assign a new ID after someone leaves the view or is hidden. |
| `address already in use`, or "Only one usage of each socket address" | Another program, or an earlier copy of the server, is using port 8080 or 50051. Stop it and try again. |
| `ModuleNotFoundError` | Activate the `ai-cam` environment, then repeat [step 3](#3-install-the-python-packages) of the installation. |
| Error about the `grpc` or Protobuf version | Run `python -m pip install --upgrade grpcio protobuf`. |

## Security and privacy

- The dashboard and gRPC port have no login or encryption, and the server listens on all network interfaces. Anyone who can reach your computer on ports 8080 or 50051 may be able to see the video. Use a trusted network, block these ports in your firewall, and do not expose them to the internet.
- Alert snapshots (`alert_*.jpg`) are not covered by `.gitignore`. Check `git status` before you commit so that you don't publish images of people.
- Tell people when they are being recorded, and follow your local laws on cameras.
