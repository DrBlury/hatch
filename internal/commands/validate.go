package commands

import (
	"bufio"
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/drblury/protoflow"
	"github.com/drblury/hatch/internal/ui"
	"github.com/spf13/cobra"
)

var (
	validateStyle = lipgloss.NewStyle().
			Foreground(lipgloss.Color("205")).
			Bold(true)
)

func NewValidateCmd() *cobra.Command {
	var (
		configFile string
		verbose    bool
	)

	cmd := &cobra.Command{
		Use:   "validate [config-file]",
		Short: "Validate Protoflow configuration",
		Long: `Validate Protoflow configuration without running the service.

This command checks:
  - Required fields for selected transport
  - Retry configuration values
  - Port ranges
  - Credential formats

Examples:
  hatch validate .env
  hatch validate --config .env --verbose`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) > 0 {
				configFile = args[0]
			}
			if configFile == "" {
				configFile = ".env"
			}

			return runValidate(configFile, verbose)
		},
	}

	cmd.Flags().StringVarP(&configFile, "config", "c", ".env", "Configuration file path (.env file)")
	cmd.Flags().BoolVarP(&verbose, "verbose", "v", false, "Show detailed validation results")

	return cmd
}

func runValidate(configFile string, verbose bool) error {
	// Check if file exists
	if _, err := os.Stat(configFile); os.IsNotExist(err) {
		return fmt.Errorf("config file not found: %s", configFile)
	}

	// Show spinner
	spinner := ui.NewSpinner("Validating configuration...")
	spinner.Start()
	defer spinner.Stop()

	// Load and parse config
	config, err := loadConfig(configFile)
	if err != nil {
		spinner.Stop()
		return fmt.Errorf("failed to load config: %w", err)
	}

	// Validate config
	if err := protoflow.ValidateConfig(config); err != nil {
		spinner.Stop()

		if verbose {
			fmt.Println()
			fmt.Println(errorStyle.Render("✗ Configuration validation failed:"))
			fmt.Println()
			fmt.Println(err.Error())
			fmt.Println()
		} else {
			fmt.Println()
			fmt.Println(errorStyle.Render("✗") + " Configuration is invalid")
			fmt.Println()
			fmt.Println("Run with --verbose for details")
			fmt.Println()
		}

		return err
	}

	spinner.Stop()

	// Print success message
	fmt.Println()
	fmt.Println(successStyle.Render("✓") + " Configuration is valid")
	fmt.Println()

	if verbose {
		printConfigSummary(config)
	}

	return nil
}

func loadConfig(filePath string) (*protoflow.Config, error) {
	// Load environment variables from .env file
	envVars, err := loadEnvFile(filePath)
	if err != nil {
		return nil, fmt.Errorf("failed to load .env file: %w", err)
	}

	// Build config from environment variables
	config := &protoflow.Config{}

	// Parse basic configuration
	config.PubSubSystem = envVars["PUB_SUB_SYSTEM"]
	config.PoisonQueue = getEnvOrDefault(envVars, "POISON_QUEUE", "failed.messages")

	// Parse transport-specific configuration
	switch config.PubSubSystem {
	case "kafka":
		brokersStr := envVars["KAFKA_BROKERS"]
		if brokersStr != "" {
			config.KafkaBrokers = strings.Split(brokersStr, ",")
			// Trim spaces from each broker
			for i, broker := range config.KafkaBrokers {
				config.KafkaBrokers[i] = strings.TrimSpace(broker)
			}
		}
		config.KafkaConsumerGroup = envVars["KAFKA_CONSUMER_GROUP"]
	case "rabbitmq":
		config.RabbitMQURL = envVars["RABBITMQ_URL"]
	case "nats":
		config.NATSURL = envVars["NATS_URL"]
	case "postgres":
		config.PostgresURL = envVars["POSTGRES_URL"]
	case "sqlite":
		config.SQLiteFile = envVars["SQLITE_FILE"]
	case "aws":
		config.AWSRegion = envVars["AWS_REGION"]
		config.AWSAccountID = envVars["AWS_ACCOUNT_ID"]
	}

	// Parse metrics configuration
	config.MetricsEnabled = getEnvBoolOrDefault(envVars, "METRICS_ENABLED", true)
	config.MetricsPort = getEnvIntOrDefault(envVars, "METRICS_PORT", 9090)

	// Parse WebUI configuration
	config.WebUIEnabled = getEnvBoolOrDefault(envVars, "WEBUI_ENABLED", true)
	config.WebUIPort = getEnvIntOrDefault(envVars, "WEBUI_PORT", 8081)

	return config, nil
}

func loadEnvFile(filePath string) (map[string]string, error) {
	file, err := os.Open(filePath)
	if err != nil {
		return nil, err
	}
	defer file.Close()

	envVars := make(map[string]string)
	scanner := bufio.NewScanner(file)

	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())

		// Skip empty lines and comments
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}

		// Parse KEY=VALUE format
		parts := strings.SplitN(line, "=", 2)
		if len(parts) != 2 {
			continue
		}

		key := strings.TrimSpace(parts[0])
		value := strings.TrimSpace(parts[1])

		// Remove quotes if present
		if len(value) >= 2 && ((value[0] == '"' && value[len(value)-1] == '"') || (value[0] == '\'' && value[len(value)-1] == '\'')) {
			value = value[1 : len(value)-1]
		}

		envVars[key] = value
	}

	if err := scanner.Err(); err != nil {
		return nil, err
	}

	return envVars, nil
}

func getEnvOrDefault(envVars map[string]string, key, defaultValue string) string {
	if value, ok := envVars[key]; ok && value != "" {
		return value
	}
	return defaultValue
}

func getEnvBoolOrDefault(envVars map[string]string, key string, defaultValue bool) bool {
	if value, ok := envVars[key]; ok && value != "" {
		if parsed, err := strconv.ParseBool(value); err == nil {
			return parsed
		}
	}
	return defaultValue
}

func getEnvIntOrDefault(envVars map[string]string, key string, defaultValue int) int {
	if value, ok := envVars[key]; ok && value != "" {
		if parsed, err := strconv.Atoi(value); err == nil {
			return parsed
		}
	}
	return defaultValue
}

func printConfigSummary(config *protoflow.Config) {
	fmt.Println(validateStyle.Render("Configuration Summary:"))
	fmt.Println()
	fmt.Printf("  Transport: %s\n", config.PubSubSystem)

	switch config.PubSubSystem {
	case "kafka":
		if len(config.KafkaBrokers) > 0 {
			fmt.Printf("  Brokers: %v\n", config.KafkaBrokers)
		}
		if config.KafkaConsumerGroup != "" {
			fmt.Printf("  Consumer Group: %s\n", config.KafkaConsumerGroup)
		}
	case "rabbitmq":
		if config.RabbitMQURL != "" {
			fmt.Printf("  URL: %s\n", redactURL(config.RabbitMQURL))
		}
	case "nats":
		if config.NATSURL != "" {
			fmt.Printf("  URL: %s\n", redactURL(config.NATSURL))
		}
	case "aws":
		if config.AWSRegion != "" {
			fmt.Printf("  Region: %s\n", config.AWSRegion)
		}
	case "sqlite":
		if config.SQLiteFile != "" {
			fmt.Printf("  Database: %s\n", config.SQLiteFile)
		}
	case "postgres":
		if config.PostgresURL != "" {
			fmt.Printf("  URL: %s\n", redactURL(config.PostgresURL))
		}
	}

	if config.PoisonQueue != "" {
		fmt.Printf("  Poison Queue: %s\n", config.PoisonQueue)
	}

	if config.MetricsEnabled {
		fmt.Printf("  Metrics: Enabled")
		if config.MetricsPort > 0 {
			fmt.Printf(" (port %d)", config.MetricsPort)
		}
		fmt.Println()
	}

	if config.WebUIEnabled {
		fmt.Printf("  WebUI: Enabled")
		if config.WebUIPort > 0 {
			fmt.Printf(" (port %d)", config.WebUIPort)
		}
		fmt.Println()
	}

	fmt.Println()
}

func redactURL(url string) string {
	// Simple redaction - replace password with ***
	// More sophisticated redaction can be added
	if len(url) > 50 {
		return url[:20] + "***REDACTED***" + url[len(url)-20:]
	}
	return "***REDACTED***"
}
