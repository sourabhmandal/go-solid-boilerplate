package config

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	awsConfig "github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/secretsmanager"
	"github.com/joho/godotenv"
)

// FetchAndSaveSecrets retrieves the secret named by AWS_SECRET_NAME from AWS Secrets Manager
// and writes the values into .env.<targetEnv>.
func FetchAndSaveSecrets(targetEnv string) error {
	secretName := strings.TrimSpace(os.Getenv("AWS_SECRET_NAME"))
	if secretName == "" {
		return fmt.Errorf("AWS_SECRET_NAME is not set; skipping AWS Secrets Manager")
	}
	region := os.Getenv("AWS_REGION")
	accessKey := os.Getenv("AWS_ACCESS_KEY_ID")
	secretKey := os.Getenv("AWS_SECRET_ACCESS_KEY")
	sessionToken := os.Getenv("AWS_SESSION_TOKEN")

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	var optFns []func(*awsConfig.LoadOptions) error
	profile := os.Getenv("AWS_PROFILE")
	if profile != "" {
		optFns = append(optFns, awsConfig.WithSharedConfigProfile(profile))
	}
	if region != "" {
		optFns = append(optFns, awsConfig.WithRegion(region))
	}
	if accessKey != "" && secretKey != "" {
		optFns = append(optFns, awsConfig.WithCredentialsProvider(
			credentials.NewStaticCredentialsProvider(accessKey, secretKey, sessionToken),
		))
	}

	awsCfg, err := awsConfig.LoadDefaultConfig(ctx, optFns...)
	if err != nil {
		return fmt.Errorf("failed to load AWS config for Secrets Manager: %w", err)
	}

	client := secretsmanager.NewFromConfig(awsCfg)
	input := &secretsmanager.GetSecretValueInput{
		SecretId: aws.String(secretName),
	}

	result, err := client.GetSecretValue(ctx, input)
	if err != nil {
		return fmt.Errorf("failed to retrieve secret %q from AWS Secrets Manager: %w", secretName, err)
	}

	var secretRaw string
	if result.SecretString != nil {
		secretRaw = *result.SecretString
	} else if len(result.SecretBinary) > 0 {
		secretRaw = string(result.SecretBinary)
	} else {
		return fmt.Errorf("secret %q contained no string or binary data", secretName)
	}

	envFileContent := formatSecretAsEnv(secretRaw)
	envFileName := fmt.Sprintf(".env.%s", targetEnv)

	if err := os.WriteFile(envFileName, []byte(envFileContent), 0600); err != nil {
		return fmt.Errorf("failed to write %s: %w", envFileName, err)
	}

	log.Printf("Successfully fetched secret %q from AWS Secrets Manager and saved to %s", secretName, envFileName)
	return nil
}

// formatSecretAsEnv formats a secret string (JSON or key=value format) into standard quoted .env syntax.
func formatSecretAsEnv(secretRaw string) string {
	trimmed := strings.TrimSpace(secretRaw)
	if strings.HasPrefix(trimmed, "{") && strings.HasSuffix(trimmed, "}") {
		var secretMap map[string]interface{}
		if err := json.Unmarshal([]byte(trimmed), &secretMap); err == nil {
			envMap := make(map[string]string, len(secretMap))
			for k, val := range secretMap {
				switch v := val.(type) {
				case string:
					envMap[k] = v
				case float64:
					if v == float64(int64(v)) {
						envMap[k] = strconv.FormatInt(int64(v), 10)
					} else {
						envMap[k] = strconv.FormatFloat(v, 'f', -1, 64)
					}
				case bool:
					envMap[k] = strconv.FormatBool(v)
				case nil:
					envMap[k] = ""
				default:
					envMap[k] = fmt.Sprintf("%v", v)
				}
			}
			if marshaled, err := godotenv.Marshal(envMap); err == nil {
				return marshaled + "\n"
			}
		}
	}

	if !strings.HasSuffix(trimmed, "\n") {
		return trimmed + "\n"
	}
	return trimmed
}
