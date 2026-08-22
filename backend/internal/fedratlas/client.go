package fedratlas

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"time"

	pb "github.com/fedratlas-org/fedratlas-sync-go/proto"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
)

// Client handles communication with Fedratlas sync engine
type Client struct {
	grpcClient pb.FedratlasServiceClient
	conn       *grpc.ClientConn
	enabled    bool
	apiBase    string
}

// Config holds Fedratlas configuration
type Config struct {
	Enabled  bool
	GRPCHost string
	GRPCPort string
	ServerID string
	APIBase  string // ✅ NEW: Your map backend API URL
}

// NewClient creates a new Fedratlas client
func NewClient(config Config) (*Client, error) {
	if !config.Enabled {
		log.Println("ℹ️ Fedratlas sync is disabled")
		return &Client{enabled: false}, nil
	}

	// ✅ Store API base for local saving
	apiBase := config.APIBase
	if apiBase == "" {
		apiBase = "http://localhost:8081"
	}

	address := config.GRPCHost + ":" + config.GRPCPort
	if config.GRPCHost == "" {
		address = "localhost:50051"
	}

	log.Printf("🔗 Connecting to Fedratlas gRPC at %s", address)
	log.Printf("🔗 API base for local save: %s", apiBase)

	conn, err := grpc.NewClient(address, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		return nil, err
	}

	client := pb.NewFedratlasServiceClient(conn)

	return &Client{
		grpcClient: client,
		conn:       conn,
		enabled:    true,
		apiBase:    apiBase,
	}, nil
}

// OnFeatureChange notifies Fedratlas AND saves locally
func (c *Client) OnFeatureChange(featureID int64, activityType string, featureData []byte, version int32, collectionID string) error {
	if !c.enabled {
		return nil
	}

	// ✅ NEW: Save to local places table first
	if err := c.saveToLocalPlaces(featureID, activityType, featureData, version, collectionID); err != nil {
		log.Printf("⚠️ Failed to save locally: %v", err)
		// Continue anyway - sync will still work
	}

	// Then sync to Fedratlas
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	req := &pb.FeatureChangeRequest{
		FeatureId:    featureID,
		ActivityType: activityType,
		FeatureData:  featureData,
		Version:      version,
		CollectionId: collectionID,
	}

	resp, err := c.grpcClient.OnFeatureChange(ctx, req)
	if err != nil {
		log.Printf("⚠️ Fedratlas sync error: %v", err)
		return err
	}

	if !resp.Success {
		log.Printf("⚠️ Fedratlas sync failed: %s", resp.Error)
		return nil
	}

	log.Printf("✅ Fedratlas sync successful for feature %d", featureID)
	return nil
}

// ✅ NEW: Save to local places table
func (c *Client) saveToLocalPlaces(featureID int64, activityType string, featureData []byte, version int32, collectionID string) error {
	if activityType == "Delete" {
		// Handle delete
		return c.deleteLocalPlace(featureID)
	}

	// Parse GeoJSON feature
	var feature map[string]interface{}
	if err := json.Unmarshal(featureData, &feature); err != nil {
		return fmt.Errorf("failed to parse feature data: %w", err)
	}

	// Extract properties
	props, ok := feature["properties"].(map[string]interface{})
	if !ok {
		props = make(map[string]interface{})
	}

	// Extract geometry
	geom, ok := feature["geometry"].(map[string]interface{})
	if !ok {
		return fmt.Errorf("missing geometry")
	}

	coords, ok := geom["coordinates"].([]interface{})
	if !ok || len(coords) < 2 {
		return fmt.Errorf("invalid coordinates")
	}

	longitude, _ := coords[0].(float64)
	latitude, _ := coords[1].(float64)

	name, _ := props["name"].(string)
	category, _ := props["category"].(string)
	description, _ := props["description"].(string)
	address, _ := props["address"].(string)
	phone, _ := props["phone"].(string)
	website, _ := props["website"].(string)

	// Get user ID (try from props, or use a default)
	userID := 1
	if uid, ok := props["user_id"].(float64); ok {
		userID = int(uid)
	}

	// Build place data
	placeData := map[string]interface{}{
		"name":        name,
		"category":    category,
		"description": description,
		"address":     address,
		"phone":       phone,
		"website":     website,
		"latitude":    latitude,
		"longitude":   longitude,
		"user_id":     userID,
	}

	// If updating, include ID
	if activityType == "Update" && featureID > 0 {
		placeData["id"] = featureID
	}

	// Call your local API
	return c.callLocalAPI(featureID, activityType, placeData)
}

func (c *Client) callLocalAPI(featureID int64, activityType string, placeData map[string]interface{}) error {
	var url string
	var method string
	var body []byte
	var err error

	switch activityType {
	case "Create":
		url = c.apiBase + "/api/places"
		method = "POST"
		body, err = json.Marshal(placeData)
	case "Update":
		url = fmt.Sprintf("%s/api/places/%d", c.apiBase, featureID)
		method = "PUT"
		body, err = json.Marshal(placeData)
	default:
		return nil
	}

	if err != nil {
		return err
	}

	req, err := http.NewRequest(method, url, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")

	// Add auth if needed (get from config)
	// req.Header.Set("Authorization", "Bearer "+token)

	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("API returned %d", resp.StatusCode)
	}

	log.Printf("✅ Saved place to local database via API")
	return nil
}

func (c *Client) deleteLocalPlace(featureID int64) error {
	url := fmt.Sprintf("%s/api/places/%d", c.apiBase, featureID)
	req, err := http.NewRequest("DELETE", url, nil)
	if err != nil {
		return err
	}

	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("API returned %d", resp.StatusCode)
	}

	log.Printf("✅ Deleted place %d from local database", featureID)
	return nil
}

// GetServerID returns this server's ID
func (c *Client) GetServerID() (string, error) {
	if !c.enabled {
		return "", nil
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	resp, err := c.grpcClient.GetServerID(ctx, &pb.GetServerIDRequest{})
	if err != nil {
		return "", err
	}

	return resp.ServerId, nil
}

// Close closes the gRPC connection
func (c *Client) Close() error {
	if c.conn != nil {
		return c.conn.Close()
	}
	return nil
}
