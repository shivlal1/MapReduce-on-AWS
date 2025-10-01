package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"
	"time"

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

type ReducerRequest struct {
	MapperOutputURLs []string `json:"mapper_output_urls"`
}

type ReducerResponse struct {
	FinalOutputURL string     `json:"final_output_url"`
	TotalWords     int        `json:"total_words"`
	UniqueWords    int        `json:"unique_words"`
	TopWords       []WordFreq `json:"top_10_words"`
	ProcessingTime float64    `json:"processing_time_seconds"`
}

type WordFreq struct {
	Word  string `json:"word"`
	Count int    `json:"count"`
}

func init() {
	// Allow override from environment variables
	if envBucket := os.Getenv("OUTPUT_BUCKET"); envBucket != "" {
		outputBucketName = envBucket
	}
	if envRegion := os.Getenv("AWS_REGION"); envRegion != "" {
		region = envRegion
	}

	// Create AWS session (SDK v1 style)
	sess := session.Must(session.NewSession(&aws.Config{
		Region: aws.String(region),
	}))
	s3Client = s3.New(sess)

	// Set gin to release mode
	gin.SetMode(gin.ReleaseMode)
}

func main() {
	r := gin.Default()
	r.POST("/reduce", handleReduce)

	port := os.Getenv("PORT")
	if port == "" {
		port = "8084" // Different port from splitter and mappers
	}

	fmt.Printf("Starting Reducer service on port %s\n", port)
	fmt.Printf("Output bucket: %s\n", outputBucketName)
	fmt.Printf("AWS Region: %s\n", region)

	r.Run(":" + port)
}

func handleReduce(c *gin.Context) {
	startTime := time.Now()

	// Parse request body
	var request ReducerRequest
	if err := c.ShouldBindJSON(&request); err != nil {
		c.JSON(400, gin.H{"error": "invalid request body: " + err.Error()})
		return
	}

	if len(request.MapperOutputURLs) == 0 {
		c.JSON(400, gin.H{"error": "mapper_output_urls is required and cannot be empty"})
		return
	}

	fmt.Printf("Reducing %d mapper outputs\n", len(request.MapperOutputURLs))

	// Aggregate all word counts
	aggregatedCounts := make(WordCount)

	// Download and merge each mapper's output
	for i, mapperURL := range request.MapperOutputURLs {
		fmt.Printf("Processing mapper output %d: %s\n", i+1, mapperURL)

		counts, err := downloadMapperOutput(mapperURL)
		if err != nil {
			c.JSON(500, gin.H{"error": fmt.Sprintf("failed to process mapper output %d: %v", i+1, err)})
			return
		}

		// Merge counts
		for word, count := range counts {
			aggregatedCounts[word] += count
		}
	}

	// Generate output filename with timestamp
	outputKey := fmt.Sprintf("final-output/word_counts_final_%s.json",
		time.Now().Format("20060102_150405"))

	// Save aggregated results
	outputURL, err := saveFinalResults(aggregatedCounts, outputKey)
	if err != nil {
		c.JSON(500, gin.H{"error": "failed to save final results: " + err.Error()})
		return
	}

	// Calculate statistics
	totalWords := 0
	for _, count := range aggregatedCounts {
		totalWords += count
	}

	// Get top 10 words
	topWords := getTopWords(aggregatedCounts, 10)

	processingTime := time.Since(startTime).Seconds()

	response := ReducerResponse{
		FinalOutputURL: outputURL,
		TotalWords:     totalWords,
		UniqueWords:    len(aggregatedCounts),
		TopWords:       topWords,
		ProcessingTime: processingTime,
	}

	c.JSON(200, response)
}

// downloadMapperOutput downloads and parses a mapper's JSON output
func downloadMapperOutput(mapperURL string) (WordCount, error) {
	// Parse S3 URL
	bucket, key, err := parseS3URL(mapperURL)
	if err != nil {
		return nil, err
	}

	// Download from S3
	result, err := s3Client.GetObject(&s3.GetObjectInput{
		Bucket: aws.String(bucket),
		Key:    aws.String(key),
	})
	if err != nil {
		return nil, fmt.Errorf("failed to download mapper output: %v", err)
	}
	defer result.Body.Close()

	// Read content
	content, err := io.ReadAll(result.Body)
	if err != nil {
		return nil, fmt.Errorf("failed to read mapper output: %v", err)
	}

	// Parse JSON
	var counts WordCount
	err = json.Unmarshal(content, &counts)
	if err != nil {
		return nil, fmt.Errorf("failed to parse mapper output JSON: %v", err)
	}

	return counts, nil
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

// getTopWords returns the top N most frequent words
func getTopWords(counts WordCount, n int) []WordFreq {
	// Convert map to slice for sorting
	words := make([]WordFreq, 0, len(counts))
	for word, count := range counts {
		words = append(words, WordFreq{Word: word, Count: count})
	}

	// Sort by count (descending) and then by word (ascending)
	sort.Slice(words, func(i, j int) bool {
		if words[i].Count != words[j].Count {
			return words[i].Count > words[j].Count
		}
		return words[i].Word < words[j].Word
	})

	// Return top N
	if len(words) < n {
		return words
	}
	return words[:n]
}

// saveFinalResults saves the aggregated word counts to S3
func saveFinalResults(counts WordCount, outputKey string) (string, error) {
	// Create a structured output with metadata
	output := struct {
		Metadata struct {
			GeneratedAt string `json:"generated_at"`
			TotalWords  int    `json:"total_words"`
			UniqueWords int    `json:"unique_words"`
		} `json:"metadata"`
		WordCounts WordCount `json:"word_counts"`
	}{}

	output.Metadata.GeneratedAt = time.Now().Format(time.RFC3339)
	output.Metadata.UniqueWords = len(counts)

	totalWords := 0
	for _, count := range counts {
		totalWords += count
	}
	output.Metadata.TotalWords = totalWords
	output.WordCounts = counts

	// Convert to pretty-printed JSON
	jsonData, err := json.MarshalIndent(output, "", "  ")
	if err != nil {
		return "", fmt.Errorf("failed to marshal results: %v", err)
	}

	// Upload to S3
	fmt.Printf("Uploading final results to %s/%s\n", outputBucketName, outputKey)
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
