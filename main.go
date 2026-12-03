/*
Basic Prometheus exporter for a Docker Swarm.  Exposes a HTTP endpoint for
Prometheus to scrape which just has the basic info on what services are
running and how many tasks are in what state for each service.
*/
package main

import (
	"context"
	"log"
	"net/http"
	"os"
	"strconv"
	"time"

	"github.com/moby/moby/client"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

const defaultScrapeTimeout = 10 * time.Second

func main() {
	dockerClient, err := client.New(client.FromEnv)
	if err != nil {
		panic(err)
	}
	defer dockerClient.Close()

	scrapeTimeout, err := scrapeTimeoutFromEnv()
	if err != nil {
		panic(err)
	}

	includeProcessMetrics, err := includeProcessMetricsFromEnv()
	if err != nil {
		panic(err)
	}

	coll := DockerServices{Client: dockerClient, scrapeTimeout: scrapeTimeout}
	if err := prometheus.Register(&coll); err != nil {
		panic(err)
	}

	// Drop default Go metrics; process metrics are opt-in.
	prometheus.Unregister(collectors.NewGoCollector())
	if !includeProcessMetrics {
		prometheus.Unregister(collectors.NewProcessCollector(collectors.ProcessCollectorOpts{}))
	}

	mux := http.NewServeMux()
	mux.Handle("/metrics", promhttp.Handler())

	server := &http.Server{
		Addr:              ":9675",
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	log.Fatal(server.ListenAndServe())
}

// DockerServices implements the Collector interface.
type DockerServices struct {
	*client.Client
	scrapeTimeout time.Duration
}

var _ prometheus.Collector = (*DockerServices)(nil)

func scrapeTimeoutFromEnv() (time.Duration, error) {
	raw := os.Getenv("SCRAPE_TIMEOUT")
	if raw == "" {
		return defaultScrapeTimeout, nil
	}
	return time.ParseDuration(raw)
}

func includeProcessMetricsFromEnv() (bool, error) {
	raw := os.Getenv("INCLUDE_PROCESS_METRICS")
	if raw == "" {
		return false, nil
	}
	return strconv.ParseBool(raw)
}

var (
	replicaCount = prometheus.NewDesc(
		"swarm_service_desired_replicas",
		"Number of replicas requested for this service",
		[]string{"service_name"}, nil,
	)
	taskCount = prometheus.NewDesc(
		"swarm_service_tasks",
		"Number of docker tasks",
		[]string{"service_name", "state"}, nil,
	)
	imageVersion = prometheus.NewDesc(
		"swarm_service_info",
		"Information about each service",
		[]string{"service_name", "image"}, nil,
	)
	lastChangeTime = prometheus.NewDesc(
		"swarm_service_change_time",
		"Time when a task state last changed",
		[]string{"service_name"}, nil,
	)
)

func (c DockerServices) Describe(ch chan<- *prometheus.Desc) {
	ch <- replicaCount
	ch <- taskCount
	ch <- imageVersion
	ch <- lastChangeTime
}

// Collect scrapes the container information from Docker.
func (c DockerServices) Collect(ch chan<- prometheus.Metric) {
	ctx, cancel := context.WithTimeout(context.Background(), c.scrapeTimeout)
	defer cancel()

	services, err := c.Client.ServiceList(ctx, client.ServiceListOptions{})
	if err != nil {
		ch <- prometheus.NewInvalidMetric(replicaCount, err)
		return
	}

	tasks, err := c.Client.TaskList(ctx, client.TaskListOptions{})
	if err != nil {
		ch <- prometheus.NewInvalidMetric(taskCount, err)
		return
	}

	for _, service := range services.Items {
		if service.Spec.Mode.Replicated != nil {
			ch <- prometheus.MustNewConstMetric(
				replicaCount,
				prometheus.GaugeValue,
				float64(*service.Spec.Mode.Replicated.Replicas),
				service.Spec.Annotations.Name,
			)
		}

		taskStates := make(map[string]int)
		taskStates["running"] = 0 // Should really do this for all potential states (https://github.com/moby/moby/blob/v1.13.1/api/types/swarm/task.go)
		var lastTaskStatusChange time.Time
		for _, task := range tasks.Items {
			if task.ServiceID == service.ID {
				taskStates[string(task.Status.State)] += 1
				if task.Status.Timestamp.After(lastTaskStatusChange) {
					lastTaskStatusChange = task.Status.Timestamp
				}
			}
		}

		for state, count := range taskStates {
			ch <- prometheus.MustNewConstMetric(
				taskCount,
				prometheus.GaugeValue,
				float64(count),
				service.Spec.Annotations.Name,
				string(state),
			)
		}

		image := ""
		if service.Spec.TaskTemplate.ContainerSpec != nil {
			image = service.Spec.TaskTemplate.ContainerSpec.Image
		}

		// See https://www.robustperception.io/exposing-the-software-version-to-prometheus
		ch <- prometheus.MustNewConstMetric(
			imageVersion,
			prometheus.GaugeValue,
			1,
			service.Spec.Annotations.Name,
			image,
		)

		ch <- prometheus.MustNewConstMetric(
			lastChangeTime,
			prometheus.GaugeValue,
			float64(lastTaskStatusChange.Unix()),
			service.Spec.Annotations.Name,
		)
	}
}
