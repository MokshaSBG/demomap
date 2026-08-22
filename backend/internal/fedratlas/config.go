package fedratlas

import "os"

func LoadConfig() Config {
	// Get API base (the map backend URL)
	apiBase := os.Getenv("API_BASE")
	if apiBase == "" {
		apiBase = "http://localhost:" + os.Getenv("PORT")
		if apiBase == "http://localhost:" {
			apiBase = "http://localhost:8081"
		}
	}

	return Config{
		Enabled:  os.Getenv("FEDRATLAS_ENABLED") != "false",
		GRPCHost: os.Getenv("FEDRATLAS_GRPC_HOST"),
		GRPCPort: os.Getenv("FEDRATLAS_GRPC_PORT"),
		ServerID: os.Getenv("FEDRATLAS_SERVER_ID"),
		APIBase:  apiBase, // ✅ NEW
	}
}
