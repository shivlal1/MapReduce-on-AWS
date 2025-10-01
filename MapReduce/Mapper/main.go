package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"regexp"
	"strings"

	"github.com/aws/aws-sdk-go/aws"
	"github.com/aws/aws-sdk-go/aws/session"
	"github.com/aws/aws-sdk-go/service/s3"
	"github.com/gin-gonic/gin"
)

var (
	s3Client         *s3.S3
	outputBucketName = "map-reduce-bucket-sivalal"
	region           = "us-east-1"
)

type WordCount map[string]int

type MapperResponse struct {
	OutputURL   string `json:"output_url"`
	WordCount   int    `json:"word_count"`
	UniqueWords int    `json:"unique_words"`
}

func init() {
	// Allow override from environment variables
	if envBucket := os.Getenv("OUTPUT_BUCKET"); envBucket != "" {
		outputBucketName = envBucket
	}
	if envRegion := os.Getenv("AWS_REGION"); envRegion != "" {
		region = envRegion
	}

	// Create AWS session (default us-east-1 if env not set)
	sess := session.Must(session.NewSession(&aws.Config{
		Region: aws.String(region),
	}))
	s3Client = s3.New(sess)

	gin.SetMode(gin.ReleaseMode)
}

func main() {
	r := gin.Default()
	r.POST("/map", handleMap)

	port := os.Getenv("PORT")
	if port == "" {
		port = "8081" // default for mapper
	}

	fmt.Printf("Starting Mapper service on port %s\n", port)
	fmt.Printf("Output bucket: %s\n", outputBucketName)
	fmt.Printf("AWS Region: %s\n", region)

	r.Run(":" + port)
}

func handleMap(c *gin.Context) {
	// Parse request body
	var request struct {
		ChunkURL string `json:"chunk_url"`
	}

	if err := c.ShouldBindJSON(&request); err != nil {
		c.JSON(400, gin.H{"error": "invalid request body: " + err.Error()})
		return
	}

	if request.ChunkURL == "" {
		c.JSON(400, gin.H{"error": "chunk_url is required"})
		return
	}

	// Parse S3 URL
	bucket, key, err := parseS3URL(request.ChunkURL)
	if err != nil {
		c.JSON(400, gin.H{"error": err.Error()})
		return
	}

	// Download chunk from S3
	fmt.Printf("Downloading chunk from bucket: %s, key: %s\n", bucket, key)
	result, err := s3Client.GetObject(&s3.GetObjectInput{
		Bucket: aws.String(bucket),
		Key:    aws.String(key),
	})
	if err != nil {
		c.JSON(500, gin.H{"error": "failed to download chunk: " + err.Error()})
		return
	}
	defer result.Body.Close()

	// Read chunk content
	content, err := io.ReadAll(result.Body)
	if err != nil {
		c.JSON(500, gin.H{"error": "failed to read chunk: " + err.Error()})
		return
	}

	// Count words
	wordCounts := countWords(string(content))

	// Create output key based on input chunk
	outputKey := createOutputKey(key)

	// Save results to S3
	outputURL, err := saveResults(wordCounts, outputKey)
	if err != nil {
		c.JSON(500, gin.H{"error": "failed to save results: " + err.Error()})
		return
	}

	// Calculate statistics
	totalWords := 0
	for _, count := range wordCounts {
		totalWords += count
	}

	response := MapperResponse{
		OutputURL:   outputURL,
		WordCount:   totalWords,
		UniqueWords: len(wordCounts),
	}

	c.JSON(200, response)
}

// parseS3URL parses an S3 URL and returns bucket and key
func parseS3URL(s3URL string) (string, string, error) {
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

// countWords counts occurrences of each word in the text
func countWords(text string) WordCount {
	text = strings.ToLower(text)

	wordRegex := regexp.MustCompile(`\b[a-z0-9]+\b`)
	words := wordRegex.FindAllString(text, -1)

	counts := make(WordCount)
	for _, word := range words {
		if len(word) < 2 {
			continue
		}
		counts[word]++
	}

	return counts
}

// createOutputKey generates output key based on input chunk key
func createOutputKey(chunkKey string) string {
	base := strings.TrimSuffix(chunkKey, ".txt")
	base = strings.Replace(base, "chunks/", "", 1)

	return fmt.Sprintf("mapper-output/%s_counts.json", base)
}

// saveResults saves word counts to S3 as JSON
func saveResults(counts WordCount, outputKey string) (string, error) {
	jsonData, err := json.MarshalIndent(counts, "", "  ")
	if err != nil {
		return "", fmt.Errorf("failed to marshal results: %v", err)
	}

	fmt.Printf("Uploading results to %s/%s\n", outputBucketName, outputKey)
	_, err = s3Client.PutObject(&s3.PutObjectInput{
		Bucket:      aws.String(outputBucketName),
		Key:         aws.String(outputKey),
		Body:        bytes.NewReader(jsonData),
		ContentType: aws.String("application/json"),
	})
	if err != nil {
		return "", fmt.Errorf("failed to upload results: %v", err)
	}

	outputURL := fmt.Sprintf("s3://%s/%s", outputBucketName, outputKey)
	return outputURL, nil
}
