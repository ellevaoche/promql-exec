package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"text/template"
	"time"

	"gopkg.in/yaml.v3"
)

// New structure with separate profiles and queries
type ProfilesConfig struct {
	Profiles map[string]Profile `yaml:"profiles"`
}

type Profile struct {
	ServerAddress string            `yaml:"serverAddress"`
	User          string            `yaml:"user"`
	Password      string            `yaml:"password"`
	Values        map[string]string `yaml:"values,omitempty"`
}

type QueriesConfig struct {
	Queries map[string]Query `yaml:"queries"`
}

type Query struct {
	Description string `yaml:"description,omitempty"`
	Query       string `yaml:"query"`
}
type PrometheusResponse struct {
	Status string `json:"status"`
	Data   Data   `json:"data"`
	Error  string `json:"error,omitempty"`
}

type Data struct {
	ResultType string   `json:"resultType"`
	Result     []Result `json:"result"`
}

type Result struct {
	Metric map[string]string `json:"metric"`
	Value  []interface{}     `json:"value"`
}

// KeyValueFlag allows multiple key=value pairs from command line
type KeyValueFlag map[string]string

func (kv *KeyValueFlag) String() string {
	return fmt.Sprintf("%v", *kv)
}

func (kv *KeyValueFlag) Set(value string) error {
	parts := strings.SplitN(value, "=", 2)
	if len(parts) != 2 {
		return fmt.Errorf("invalid format, expected key=value, got: %s", value)
	}
	if *kv == nil {
		*kv = make(map[string]string)
	}
	(*kv)[parts[0]] = parts[1]
	return nil
}

func main() {
	// New flags
	profilesFile := flag.String("profiles", "profiles/profiles.yaml", "Path to profiles config file")
	queriesDir := flag.String("queries", "queries", "Path to queries directory")
	profileName := flag.String("profile", "", "Profile name to use")
	queryName := flag.String("query", "", "Query name to use")
	listProfiles := flag.Bool("list-profiles", false, "List available profiles")
	listQueries := flag.Bool("list-queries", false, "List available queries")

	// Values flags
	var cliValues KeyValueFlag
	flag.Var(&cliValues, "set", "Set or override template values (can be used multiple times): -set key=value")

	// Output flags
	verbose := flag.Bool("verbose", false, "Verbose output")
	pretty := flag.Bool("pretty", false, "Pretty print JSON response")
	flag.Parse()

	// Load profiles
	profiles, err := loadProfiles(*profilesFile)
	if err != nil {
		log.Fatalf("Error loading profiles: %v", err)
	}

	// Load queries from directory
	queries, err := loadQueriesFromDir(*queriesDir)
	if err != nil {
		log.Fatalf("Error loading queries: %v", err)
	}

	// List profiles
	if *listProfiles {
		fmt.Println("Available profiles:")
		for name, profile := range profiles.Profiles {
			fmt.Printf("  - %s: %s (user: %s)\n", name, profile.ServerAddress, profile.User)
		}
		return
	}

	// List queries
	if *listQueries {
		fmt.Println("Available queries:")
		for name, query := range queries.Queries {
			desc := query.Description
			if desc == "" {
				desc = "No description"
			}
			fmt.Printf("  - %s: %s\n", name, desc)
		}
		return
	}

	// Validate profile and query
	if *profileName == "" || *queryName == "" {
		log.Fatal("Both -profile and -query must be specified (or use -config for legacy mode)")
	}

	profile, ok := profiles.Profiles[*profileName]
	if !ok {
		log.Fatalf("Profile '%s' not found", *profileName)
	}

	query, ok := queries.Queries[*queryName]
	if !ok {
		log.Fatalf("Query '%s' not found", *queryName)
	}

	// Merge profile values with CLI values (CLI values override profile values)
	mergedValues := mergeValues(profile.Values, cliValues)

	// Render query template with merged values
	renderedQuery, err := renderTemplateWithMap(query.Query, mergedValues)
	if err != nil {
		log.Fatalf("Error rendering query template: %v", err)
	}

	if *verbose {
		fmt.Printf("Profile: %s\n", *profileName)
		fmt.Printf("Server: %s\n", profile.ServerAddress)
		fmt.Printf("Query: %s\n", *queryName)
		if query.Description != "" {
			fmt.Printf("Description: %s\n", query.Description)
		}
		fmt.Printf("Values: %v\n", mergedValues)
		fmt.Printf("Rendered Query: %s\n", renderedQuery)
		fmt.Printf("User: %s\n", profile.User)
		fmt.Println(strings.Repeat("-", 80))
	}

	// Execute query
	result, err := executeQuery(
		profile.ServerAddress,
		renderedQuery,
		profile.User,
		profile.Password,
	)
	if err != nil {
		log.Fatalf("Error executing query: %v", err)
	}

	printResponse(result, *pretty)
}

func loadProfiles(filename string) (*ProfilesConfig, error) {
	data, err := os.ReadFile(filename)
	if err != nil {
		return nil, fmt.Errorf("failed to read profiles file: %w", err)
	}

	var config ProfilesConfig
	if err := yaml.Unmarshal(data, &config); err != nil {
		return nil, fmt.Errorf("failed to parse profiles file: %w", err)
	}

	return &config, nil
}

func loadQueries(filename string) (*QueriesConfig, error) {
	data, err := os.ReadFile(filename)
	if err != nil {
		return nil, fmt.Errorf("failed to read queries file: %w", err)
	}

	var config QueriesConfig
	if err := yaml.Unmarshal(data, &config); err != nil {
		return nil, fmt.Errorf("failed to parse queries file: %w", err)
	}

	return &config, nil
}

func loadQueriesFromDir(dir string) (*QueriesConfig, error) {
	// Check if path exists
	info, err := os.Stat(dir)
	if err != nil {
		return nil, fmt.Errorf("failed to access queries path: %w", err)
	}

	// If it's a single file (for backward compatibility)
	if !info.IsDir() {
		return loadQueries(dir)
	}

	// Read all yaml files from directory
	files, err := filepath.Glob(filepath.Join(dir, "*.yaml"))
	if err != nil {
		return nil, fmt.Errorf("failed to glob yaml files: %w", err)
	}

	// Also check for .yml extension
	ymlFiles, err := filepath.Glob(filepath.Join(dir, "*.yml"))
	if err != nil {
		return nil, fmt.Errorf("failed to glob yml files: %w", err)
	}
	files = append(files, ymlFiles...)

	if len(files) == 0 {
		return nil, fmt.Errorf("no yaml files found in directory: %s", dir)
	}

	// Merge all queries from all files
	mergedConfig := &QueriesConfig{
		Queries: make(map[string]Query),
	}

	for _, file := range files {
		config, err := loadQueries(file)
		if err != nil {
			return nil, fmt.Errorf("failed to load queries from %s: %w", file, err)
		}

		// Merge queries
		for name, query := range config.Queries {
			if _, exists := mergedConfig.Queries[name]; exists {
				log.Printf("Warning: duplicate query name '%s' in file %s, overwriting", name, file)
			}
			mergedConfig.Queries[name] = query
		}
	}

	return mergedConfig, nil
}

func mergeValues(profileValues map[string]string, cliValues map[string]string) map[string]string {
	// Start with profile values
	merged := make(map[string]string)
	for k, v := range profileValues {
		merged[k] = v
	}

	// Override with CLI values
	for k, v := range cliValues {
		merged[k] = v
	}

	return merged
}
func renderTemplateWithMap(queryTemplate string, values map[string]string) (string, error) {
	tmpl, err := template.New("query").Parse(queryTemplate)
	if err != nil {
		return "", fmt.Errorf("failed to parse template: %w", err)
	}

	var buf strings.Builder
	if err := tmpl.Execute(&buf, values); err != nil {
		return "", fmt.Errorf("failed to execute template: %w", err)
	}

	return buf.String(), nil
}

func printResponse(result []byte, pretty bool) {
	// Parse response
	var response PrometheusResponse
	if err := json.Unmarshal(result, &response); err != nil {
		log.Fatalf("Error parsing response: %v", err)
	}

	// Check status
	if response.Status != "success" {
		fmt.Printf("Query failed: %s\n", response.Error)
		os.Exit(1)
	}

	// Print results
	if pretty {
		prettyJSON, err := json.MarshalIndent(response, "", "  ")
		if err != nil {
			log.Fatalf("Error formatting JSON: %v", err)
		}
		fmt.Println(string(prettyJSON))
	} else {
		fmt.Printf("Status: %s\n", response.Status)
		fmt.Printf("Result Type: %s\n", response.Data.ResultType)
		fmt.Printf("Number of results: %d\n\n", len(response.Data.Result))

		for i, res := range response.Data.Result {
			fmt.Printf("Result %d:\n", i+1)
			fmt.Printf("  Metric: %v\n", res.Metric)
			if len(res.Value) >= 2 {
				timestamp := res.Value[0].(float64)
				value := res.Value[1].(string)
				fmt.Printf("  Time: %s\n", time.Unix(int64(timestamp), 0).Format(time.RFC3339))
				fmt.Printf("  Value: %s\n", value)
			}
			fmt.Println()
		}
	}
}

func executeQuery(serverAddress, query, user, password string) ([]byte, error) {
	// Build URL
	baseURL := strings.TrimSuffix(serverAddress, "/")
	apiURL := fmt.Sprintf("%s/api/v1/query", baseURL)

	// Add query parameter
	params := url.Values{}
	params.Add("query", query)
	fullURL := fmt.Sprintf("%s?%s", apiURL, params.Encode())

	// Create request
	req, err := http.NewRequest("GET", fullURL, nil)
	if err != nil {
		return nil, fmt.Errorf("failed to create request: %w", err)
	}

	// Add basic auth if provided
	if user != "" && password != "" {
		req.SetBasicAuth(user, password)
	}

	// Execute request
	client := &http.Client{
		Timeout: 30 * time.Second,
	}

	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("failed to execute request: %w", err)
	}
	defer resp.Body.Close()

	// Read response
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("failed to read response: %w", err)
	}

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("unexpected status code: %d, body: %s", resp.StatusCode, string(body))
	}

	return body, nil
}
