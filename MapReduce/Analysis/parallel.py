# parallel_time_plot.py
import time
import requests
import json
import matplotlib.pyplot as plt
import concurrent.futures

# Service endpoints
SPLITTER_URL = "http://54.237.192.236:8080"
MAPPER_URLS = [
    "http://44.204.69.171:8081",
    "http://18.209.33.162:8081",
    "http://44.220.135.131:8081",
]
REDUCER_URL = "http://54.89.79.209:8084"

file_sizes = {
    "1MB": "s3://map-reduce-bucket-sivalal/input/1mb.txt",
    "5MB": "s3://map-reduce-bucket-sivalal/input/5mb.txt",
    "10MB": "s3://map-reduce-bucket-sivalal/input/10mb.txt",
    "50MB": "s3://map-reduce-bucket-sivalal/input/50mb.txt",
}

results = {}

for size, url in file_sizes.items():
    print(f"Processing {size} file...")
    start_time = time.time()

    try:
        # 1. Split
        split_resp = requests.get(f"{SPLITTER_URL}/split?url={url}")
        split_resp.raise_for_status()
        chunks = split_resp.json()["chunks"]

        # 2. Map (parallel)
        mapper_outputs = [None] * len(chunks)

        def process_chunk(index, chunk_url):
            mapper_resp = requests.post(f"{MAPPER_URLS[index]}/map",
                                        json={"chunk_url": chunk_url})
            mapper_resp.raise_for_status()
            mapper_data = mapper_resp.json()
            mapper_outputs[index] = mapper_data["output_url"]
            return mapper_data

        # Execute mappers in parallel
        with concurrent.futures.ThreadPoolExecutor(max_workers=3) as executor:
            future_to_index = {}
            for i, chunk in enumerate(chunks):
                future = executor.submit(process_chunk, i, chunk)
                future_to_index[future] = i

            # Wait for all to complete
            for future in concurrent.futures.as_completed(future_to_index):
                future.result()  # This will raise exception if mapper failed

        # 3. Reduce
        reduce_payload = {"mapper_output_urls": mapper_outputs}
        reduce_resp = requests.post(f"{REDUCER_URL}/reduce", json=reduce_payload)
        reduce_resp.raise_for_status()

        # Calculate total time
        total_time = time.time() - start_time
        results[size] = total_time
        print(f"  Completed in {total_time:.2f}s")

    except Exception as e:
        print(f"  Error: {e}")

# Plot results
if results:
    plt.figure(figsize=(10, 6))

    # Convert MB values to numeric for proper ordering
    size_order = ["1MB", "5MB", "10MB", "50MB"]
    sizes = [s for s in size_order if s in results]
    times = [results[s] for s in sizes]

    plt.plot(sizes, times, 'b-o', linewidth=3, markersize=10)
    plt.xlabel("File Size", fontsize=12)
    plt.ylabel("Total Processing Time (seconds)", fontsize=12)
    plt.title("MapReduce Performance vs File Size (Parallel Execution)", fontsize=14)
    plt.grid(True, alpha=0.3)

    # Add value labels on points
    for size, time in zip(sizes, times):
        plt.annotate(f'{time:.1f}s',
                     (size, time),
                     textcoords="offset points",
                     xytext=(0,10),
                     ha='center')

    plt.tight_layout()
    plt.savefig("parallel_time_vs_filesize.png", dpi=300)
    plt.show()

    # Print results
    print("\nResults Summary:")
    print("-" * 30)
    for size in sizes:
        print(f"{size}: {results[size]:.2f} seconds")
else:
    print("No results to plot!")
