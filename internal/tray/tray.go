package tray

// Callbacks wires System Tray actions to the running print server.
type Callbacks struct {
	DashboardURL string
	OnRestart    func() string // Restarts bridge and returns updated status label
	OnQuit       func()        // Called before process exits
}

// Controller controls the OS tray icon / lifecycle runner.
type Controller interface {
	Run() error
	SetStatus(statusText string)
	Quit()
}
