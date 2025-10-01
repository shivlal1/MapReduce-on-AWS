# MapReduce Word Count on AWS

# MapReduce on AWS

This project implements a simple **MapReduce pipeline** using **AWS ECS, ECR, and S3**.

* **Splitter (ECS Task)**: Takes an S3 text file URL, splits it into 3 equal chunks, stores them back in S3, and returns chunk URLs.
* **Mappers (3 ECS Tasks)**: Each mapper reads one chunk, counts word occurrences, writes results as JSON to S3, and returns output URLs.
* **Reducer (ECS Task)**: Collects mapper outputs, aggregates word counts, saves final JSON to S3, and returns the final URL.
  
## Running the Pipeline

### Step 1: Split the File

Split your input file into chunks:

```bash
http://54.237.192.236:8080/split?url=s3://map-reduce-bucket-sivalal/input/s3-bucket-test-file.txt
```

The splitter will:
- Download the file from the S3 URL
- Split it into 3 equal-sized chunks
- Upload chunks back to S3
- Return the chunk URLs

### Step 2: Map Each Chunk

Process each chunk with a separate mapper instance:

**Mapper 1:**
```bash
curl -X POST http://18.209.33.162:8081/map \
  -H "Content-Type: application/json" \
  -d '{"chunk_url": "s3://map-reduce-bucket-sivalal/chunks/s3-bucket-test-file_chunk_0.txt"}'
```

### Step 3: Reduce Results

Aggregate all mapper outputs:

```bash
curl -X POST http://54.89.79.209:8084/reduce \
  -H "Content-Type: application/json" \
  -d '{
    "mapper_output_urls": [
      "s3://map-reduce-bucket-sivalal/mapper-output/s3-bucket-test-file_chunk_0_counts.json",
      "s3://map-reduce-bucket-sivalal/mapper-output/s3-bucket-test-file_chunk_1_counts.json",
      "s3://map-reduce-bucket-sivalal/mapper-output/s3-bucket-test-file_chunk_2_counts.json"
    ]
  }'
```

The reducer will aggregate all word counts and save the final result to S3.

## Performance Analysis: Sequential vs Parallel MapReduce

### Key Results
- **2.3x average speedup** with parallel execution
- **Sequential**: 1.1s → 26.4s (1MB → 50MB)
- **Parallel**: 0.8s → 11.6s (1MB → 50MB)

### Speedup by File Size ( Screenshot attached in Analysis folder)
| File Size | Sequential | Parallel | Speedup |
|-----------|------------|----------|---------|
| 1MB       | 1.1s       | 0.8s     | 1.38x   |
| 5MB       | 3.5s       | 2.4s     | 1.46x   |
| 10MB      | 5.8s       | 3.0s     | 1.93x   |
| 50MB      | 26.4s      | 11.6s    | 2.28x   |

### Key Insights
1. **Better efficiency with larger files**: 46% efficiency (1MB) → 76% efficiency (50MB)
2. **Linear scaling**: Both implementations scale linearly with file size
3. **Parallel processing rate**: ~0.23 seconds/MB vs ~0.53 seconds/MB (sequential)

### Conclusion
The MapReduce implementation successfully demonstrates **2.3x faster processing** through parallelization, with efficiency improving as file size increases. This validates the effectiveness of distributed processing for large-scale data operations.
