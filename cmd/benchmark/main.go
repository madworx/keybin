package main

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"os"
	"sort"
	"sync"
	"time"

	"github.com/ProtonMail/go-crypto/openpgp"
	"github.com/ProtonMail/go-crypto/openpgp/armor"
	"github.com/ProtonMail/go-crypto/openpgp/packet"
	"github.com/google/uuid"
	"github.com/madworx/keybin/internal"
	"github.com/madworx/keybin/internal/client"
)

/*
Give me a skeleton for a golang cli utility for benchmkaring. It should take the following arguments:

- host_id: optional, defaults to OS hostname. if specified must not be empty.
- url: URL of server to be benchmarked. must validate url.
- iterations: optional. default of 100.000. must reject non-integers and < 1.
- profiles: optional. comma separated list. defaults to "std". should reject unknown values.
- clients: comma separated list of integers. optional. defaults to 1,10,100. must reject non-integers and < 1.
- percentiles: comma separated list of integers. optional. defaults to 50,90,95. must reject non-integers and <1.
*/

// BenchmarkOutput represents the output of a benchmark run.
type BenchmarkOutput struct {
	// StartTime is the start time of the benchmark.
	StartTime string `json:"start"`
	// EndTime is the end time of the benchmark.
	EndTime string `json:"end"`
	// ID is a unique identifier for the benchmark, such as a git commit hash or tag.
	ID string `json:"id"`
	// HostID is a unique identifier for the host that ran the benchmark. (E.g. hostname, or "github actions")
	HostID string `json:"host"`
	// Profiles is a collection of profiles describing how the benchmark was performed.
	Profiles map[string]BenchmarkProfile `json:"prof"`
}

// BenchmarkProfile describes a single benchmark profile, which includes various client statistics.
type BenchmarkProfile struct {
	// Iterations is the number of iterations for the benchmark.
	Iterations int `json:"i"`
	// Clients maps the number of parallel clients to their respective statistics.
	Clients map[int]ClientStats `json:"c"`
}

// ClientStats contains statistics for a specific number of clients, categorized by percentile.
type ClientStats struct {
	// PercentileMap maps percentile values to operation statistics.
	PercentileMap map[int]OperationStats `json:"p"`
}

// OperationStats contains the operation statistics for a given percentile.
type OperationStats struct {
	// GetIndex is average latency for the GetIndex operation expressed in nanoseconds.
	GetIndex uint64 `json:"get_index"`
	// GetUUID is average latency for the GetUUID operation expressed in nanoseconds.
	GetUUID uint64 `json:"get_uuid"`
	// GetKey is the average latency for the GetKey operation expressed in nanoseconds.
	GetKey uint64 `json:"get_key"`
	// GetData is the average latency for the GetData operation expressed in nanoseconds.
	GetData uint64 `json:"get_data"`
	// StoreData is the average latency for the StoreData operation	expressed in nanoseconds.
	StoreData uint64 `json:"put_data"`
	// StoreKey is the average latency for the StoreKey operation expressed in nanoseconds.
	StoreKey uint64 `json:"put_key"`
}

func main() {
	config, err := parseArgs()
	if err != nil {
		fmt.Println("Error parsing arguments:", err)
		os.Exit(1)
	}

	fmt.Printf("Benchmarking %s with config: %+v\n", config.URL, config)
	// Implement benchmarking logic here

	//hostname, err := os.Hostname()
	//if err != nil {
	//	panic(err)
	//}

	/*
		// Example instantiation
		output := BenchmarkOutput{
			StartTime: "2024-02-18T00:00:00Z",
			EndTime:   "2024-02-18T01:00:00Z",
			ID:        "some-git-hash-or-tag",
			HostID:    hostname,
			Profiles: map[string]BenchmarkProfile{
				"std": {
					Iterations: 10000,
					Clients: map[int]ClientStats{
						1: {
							PercentileMap: map[int]OperationStats{
								50: {GetIndex: 5, GetUUID: 6, GetKey: 7, GetData: 8, StoreData: 9, StoreKey: 10},
								90: {GetIndex: 15, GetUUID: 16, GetKey: 17, GetData: 18, StoreData: 19, StoreKey: 20},
								99: {GetIndex: 25, GetUUID: 26, GetKey: 27, GetData: 28, StoreData: 29, StoreKey: 30},
							},
						},
						10: {
							PercentileMap: map[int]OperationStats{
								50: {GetIndex: 35, GetUUID: 36, GetKey: 37, GetData: 38, StoreData: 39, StoreKey: 40},
								90: {GetIndex: 45, GetUUID: 46, GetKey: 47, GetData: 48, StoreData: 49, StoreKey: 50},
								99: {GetIndex: 55, GetUUID: 56, GetKey: 57, GetData: 58, StoreData: 59, StoreKey: 60},
							},
						},
						100: {
							PercentileMap: map[int]OperationStats{
								50: {GetIndex: 65, GetUUID: 66, GetKey: 67, GetData: 68, StoreData: 69, StoreKey: 70},
								90: {GetIndex: 75, GetUUID: 76, GetKey: 77, GetData: 78, StoreData: 79, StoreKey: 80},
								99: {GetIndex: 85, GetUUID: 86, GetKey: 87, GetData: 88, StoreData: 89, StoreKey: 90},
							},
						},
					},
				},
			},
		}

		json, err := json.Marshal(output)
		if err != nil {
			panic(err)
		}
		fmt.Println(string(json))
	*/
	// The server only accepts valid keys.
	p, err := generatePublicKey()
	if err != nil {
		fmt.Println("Error generating PGP key:", err)
		os.Exit(1)
	}
	d := internal.ServerAvailableDurations[0].String()

	var wg sync.WaitGroup
	type rawStats struct {
		getIndexRaw  []time.Duration
		storeKeyRaw  []time.Duration
		getKeyRaw    []time.Duration
		storeDataRaw []time.Duration
	}

	// Create gofunc for each number of clients using for range
	for _, numParallelClients := range config.Clients {
		fmt.Printf("Parallel clients: %d\n", numParallelClients)
		rawStatsChan := make(chan rawStats, numParallelClients)
		for clientNo := 0; clientNo < numParallelClients; clientNo++ {
			wg.Add(1)
			go func(rawStatsChan chan<- rawStats) {
				var getIndexDurations []time.Duration = make([]time.Duration, config.Iterations)
				var storeKeyDurations []time.Duration = make([]time.Duration, config.Iterations)
				var getKeyDurations []time.Duration = make([]time.Duration, config.Iterations)
				var storeDataDurations []time.Duration = make([]time.Duration, config.Iterations)
				defer wg.Done()
				for i := 0; i < config.Iterations; i++ {
					duration, err := getIndex(&config.URL)
					if err != nil {
						panic(err)
					}
					getIndexDurations[i] = duration

					_, duration, err = client.UploadPublicKey(&config.URL, &p, &d)
					if err != nil {
						panic(err)
					}
					storeKeyDurations[i] = duration

					uid := uuid.New().String()
					_, duration, err = client.DownloadPublicKey(config.URL + "/" + uid + "/key")
					if err != nil {
						panic(err)
					}
					getKeyDurations[i] = duration

					encryptedData := bytes.NewReader([]byte("encryptedData"))
					_, err = client.UploadEncryptedData(config.URL+"/"+uid+"/data", encryptedData)
					if err != nil {
						panic(err)
					}
					storeDataDurations[i] = duration
				}
				rawStatsChan <- rawStats{
					storeKeyRaw:  storeKeyDurations,
					getKeyRaw:    getKeyDurations,
					getIndexRaw:  getIndexDurations,
					storeDataRaw: storeDataDurations,
				}
			}(rawStatsChan)
		}
		wg.Wait()
		// Read all rawStats from rawStatsChan and aggregate them
		close(rawStatsChan)
		var storeKeyDurations []time.Duration = make([]time.Duration, 0)
		var getKeyDurations []time.Duration = make([]time.Duration, 0)
		var getIndexDurations []time.Duration = make([]time.Duration, 0)
		var storeDataDurations []time.Duration = make([]time.Duration, 0)
		for rawStats := range rawStatsChan {
			storeKeyDurations = append(storeKeyDurations, rawStats.storeKeyRaw...)
			getKeyDurations = append(getKeyDurations, rawStats.getKeyRaw...)
			getIndexDurations = append(getIndexDurations, rawStats.getIndexRaw...)
			storeDataDurations = append(storeDataDurations, rawStats.storeDataRaw...)
		}
		// Calculate percentiles from config.Percentiles using calculatePercentils function of storeKeyRaw and print output
		storeKeyPercentiles := calculatePercentiles(storeKeyDurations, config.Percentiles)
		getKeyPercentiles := calculatePercentiles(getKeyDurations, config.Percentiles)
		getIndexPercentiles := calculatePercentiles(getIndexDurations, config.Percentiles)
		storeDataPercentiles := calculatePercentiles(storeDataDurations, config.Percentiles)

		// Copilot: Add storeDataPercentiles to table!
		fmt.Println("| Percentile |  GetIndex  |  StoreKey  |  GetKey    |  StoreData |")
		fmt.Println("|------------|------------|------------|------------|------------|")
		for _, p := range config.Percentiles {
			fmt.Printf("| %10d | %10v | %10v | %10v | %10v |\n",
				p, storeKeyPercentiles[p], getKeyPercentiles[p], getIndexPercentiles[p], storeDataPercentiles[p])
		}
	}
}

// generatePublicKey creates a new PGP key and returns its ASCII armored public part.
func generatePublicKey() ([]byte, error) {
	entity, err := openpgp.NewEntity("Keybin Benchmark", "", "benchmark@keybin.invalid",
		&packet.Config{Algorithm: packet.PubKeyAlgoEdDSA})
	if err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	w, err := armor.Encode(&buf, openpgp.PublicKeyType, nil)
	if err != nil {
		return nil, err
	}
	if err := entity.Serialize(w); err != nil {
		return nil, err
	}
	if err := w.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func calculatePercentiles(durations []time.Duration, percentiles []int) map[int]time.Duration {
	sort.Slice(durations, func(i, j int) bool {
		return durations[i] < durations[j]
	})

	results := make(map[int]time.Duration)
	n := len(durations)

	for _, p := range percentiles {
		if p < 0 || p > 100 {
			panic("percentile %d out of bounds. must be between 0 and 100.")
		}

		// Calculate the position in the slice for the percentile
		pos := float64(p) / 100.0 * float64(n-1)
		lowerIndex := int(pos)
		if lowerIndex == n-1 || n == 1 {
			// If the calculated position is the last element or the slice has only one element
			results[p] = durations[lowerIndex]
		} else {
			upperIndex := lowerIndex + 1
			weight := pos - float64(lowerIndex)
			// Calculate the weighted average for the interpolation
			weightedDuration := time.Duration(float64(durations[lowerIndex])*(1-weight) + float64(durations[upperIndex])*weight)
			results[p] = weightedDuration
		}
	}

	return results
}

func getIndex(url *string) (time.Duration, error) {
	// Using http.GET get entire contents, throw it away and then return the time it took
	start := time.Now()
	client := &http.Client{}
	resp, err := client.Get(*url)
	if err != nil {
		return 0, fmt.Errorf("failed to GET index: %w", err)
	}
	defer resp.Body.Close()
	_, err = io.ReadAll(resp.Body)
	if err != nil {
		return 0, fmt.Errorf("failed to read response body: %w", err)
	}
	return time.Since(start), nil
}
