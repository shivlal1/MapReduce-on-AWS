package main

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/gin-gonic/gin"
)

var (
	s3Client         *s3.Client
	outputBucketName = "map-reduce-bucket-sivalal"
	region           = "us-east-1"
)

func init() {
	// Allow override from environment variables
	if envBucket := os.Getenv("OUTPUT_BUCKET"); envBucket != "" {
		outputBucketName = envBucket
	}
	if envRegion := os.Getenv("AWS_REGION"); envRegion != "" {
		region = envRegion
	}

	// Create AWS config
	cfg, err := config.LoadDefaultConfig(context.TODO(),
		config.WithRegion(region),
	)
	if err != nil {
		panic(fmt.Sprintf("unable to load SDK config: %v", err))
	}

	s3Client = s3.NewFromConfig(cfg)
}

func main() {
	r := gin.Default()
	r.GET("/split", handleSplit)

	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}

	fmt.Printf("Starting server on port %s\n", port)
	fmt.Printf("Output bucket: %s\n", outputBucketName)
	fmt.Printf("AWS Region: %s\n", region)

	r.Run(":" + port)
}

func handleSplit(c *gin.Context) {
	// Get S3 URL from query parameter
	s3URL := c.Query("url")
	if s3URL == "" {
		c.JSON(400, gin.H{"error": "url parameter required"})
		return
	}

	// Parse S3 URL
	bucket, key, err := parseS3URL(s3URL)
	if err != nil {
		c.JSON(400, gin.H{"error": err.Error()})
		return
	}

	// Download file from S3
	fmt.Printf("Downloading from bucket: %s, key: %s\n", bucket, key)
	result, err := s3Client.GetObject(context.TODO(), &s3.GetObjectInput{
		Bucket: aws.String(bucket),
		Key:    aws.String(key),
	})
	if err != nil {
		c.JSON(500, gin.H{"error": "failed to download file: " + err.Error()})
		return
	}
	defer result.Body.Close()

	// Read entire content
	content, err := io.ReadAll(result.Body)
	if err != nil {
		c.JSON(500, gin.H{"error": "failed to read file: " + err.Error()})
		return
	}

	// Split content into chunks
	chunks := splitIntoChunks(string(content), 3)

	// Check if output bucket exists (optional but helpful)
	err = checkBucketExists(outputBucketName)
	if err != nil {
		c.JSON(500, gin.H{
			"error": fmt.Sprintf("output bucket '%s' does not exist or is not accessible: %v", outputBucketName, err),
			"hint":  "Create the bucket with: aws s3 mb s3://" + outputBucketName + " --region " + region,
		})
		return
	}

	// Upload chunks to S3
	chunkURLs, err := uploadChunks(chunks, key)
	if err != nil {
		c.JSON(500, gin.H{"error": err.Error()})
		return
	}

	c.JSON(200, gin.H{
		"chunks":        chunkURLs,
		"source":        s3URL,
		"output_bucket": outputBucketName,
		"chunk_count":   len(chunks),
	})
}

// parseS3URL parses an S3 URL and returns bucket and key
func parseS3URL(s3URL string) (string, string, error) {
	// Expect URL format: s3://bucket-name/key
	if !strings.HasPrefix(s3URL, "s3://") {
		return "", "", fmt.Errorf("invalid S3 URL format, must start with s3://")
	}

	trimmed := strings.TrimPrefix(s3URL, "s3://")
	firstSlash := strings.Index(trimmed, "/")
	if firstSlash == -1 {
		return "", "", fmt.Errorf("invalid S3 URL, missing key")
	}

	bucket := trimmed[:firstSlash]
	key := trimmed[firstSlash+1:]

	if bucket == "" || key == "" {
		return "", "", fmt.Errorf("invalid S3 URL, empty bucket or key")
	}

	return bucket, key, nil
}

// splitIntoChunks splits text into n chunks by words
func splitIntoChunks(text string, n int) []string {
	words := strings.Fields(text)
	if len(words) == 0 {
		return []string{}
	}

	chunks := make([]string, n)
	chunkSize := len(words) / n

	for i := 0; i < n; i++ {
		start := i * chunkSize
		end := start + chunkSize

		// Last chunk gets remaining words
		if i == n-1 {
			end = len(words)
		}

		if start < len(words) {
			chunks[i] = strings.Join(words[start:end], " ")
		}
	}

	return chunks
}

// checkBucketExists checks if the bucket exists and is accessible
func checkBucketExists(bucketName string) error {
	_, err := s3Client.HeadBucket(context.TODO(), &s3.HeadBucketInput{
		Bucket: aws.String(bucketName),
	})
	return err
}

// uploadChunks uploads chunks to S3 and returns their URLs
func uploadChunks(chunks []string, originalKey string) ([]string, error) {
	// Extract base filename without extension
	baseKey := strings.TrimSuffix(originalKey, ".txt")
	if lastSlash := strings.LastIndex(baseKey, "/"); lastSlash != -1 {
		baseKey = baseKey[lastSlash+1:]
	}

	var chunkURLs []string
	for i, chunk := range chunks {
		// Create a meaningful chunk key
		chunkKey := fmt.Sprintf("chunks/%s_chunk_%d.txt", baseKey, i)

		fmt.Printf("Uploading chunk %d to %s/%s\n", i, outputBucketName, chunkKey)

		_, err := s3Client.PutObject(context.TODO(), &s3.PutObjectInput{
			Bucket:      aws.String(outputBucketName),
			Key:         aws.String(chunkKey),
			Body:        bytes.NewReader([]byte(chunk)),
			ContentType: aws.String("text/plain"),
		})
		if err != nil {
			return nil, fmt.Errorf("failed to upload chunk %d: %v", i, err)
		}

		chunkURLs = append(chunkURLs, fmt.Sprintf("s3://%s/%s", outputBucketName, chunkKey))
	}

	return chunkURLs, nil
}

// Optional: Add a health check endpoint
func init() {
	gin.SetMode(gin.ReleaseMode)
}
