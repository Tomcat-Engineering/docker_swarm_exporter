# Docker Swarm Prometheus Exporter

Basic Prometheus exporter for a Docker Swarm.  

Exposes a `/metrics` HTTP endpoint for Prometheus to scrape which  has basic info on what services are running and how many tasks are in what state for each service.

By default the endpoint is on port 9675 in accordance with [the Prometheus Default Port Allocations](https://github.com/prometheus/prometheus/wiki/Default-port-allocations).

## Running

There are two ways that you can run this:

### Standalone

You can run the binary on the docker host.  It will need permission to access the docker daemon socket.  

### Inside Docker

You can run the exporter as a container inside docker.  For this to work you have to bind-mount `/var/run/docker.sock` from the host machine into the container.  An example docker-compose file is provided, though you should productionise this before using it.

A pre-built image is [available on Docker Hub](https://hub.docker.com/r/tomcatengineering/docker_swarm_exporter).

## Configuration

This is done by setting environment variables:

| Variable | Default | Description |
|----------|---------|-------------|
| `SCRAPE_TIMEOUT` | `10s` | Maximum total time allowed for both Docker API calls during a `/metrics` scrape. Uses [Go duration syntax](https://pkg.go.dev/time#ParseDuration) (e.g. `5s`, `1m`). |
| `INCLUDE_PROCESS_METRICS` | `false` | Include Prometheus `process_*` metrics relating to the exporter process itself. Parsed with [`strconv.ParseBool`](https://pkg.go.dev/strconv#ParseBool) (`1`/`0`, `true`/`false`, etc.). |

## Metrics Exposed

### `swarm_service_tasks`

Number of tasks for each service in each state.  At the moment we don't include zero values (which is against Prometheus guidelines but reduces the amount of data by an order of magnitude).

### `swarm_service_desired_replicas`

Number of tasks which each service is supposed to be running.

### `swarm_service_info`

Version info about the image used to run a service.  The useful stuff is in the labels, the value is always 1 (see [https://www.robustperception.io/exposing-the-software-version-to-prometheus](https://www.robustperception.io/exposing-the-software-version-to-prometheus)).

### `swarm_service_change_time`

The most recent time when any of the tasks for a service changed state, as a unix timestamp.


## Example

This is the (relevant) output from an example stack called `test` with two services - `redis` and the exporter itself.

```
# HELP swarm_service_change_time Time when a task state last changed
# TYPE swarm_service_change_time gauge
swarm_service_change_time{service_name="test_prometheus_exporter"} 1.581768126e+09
swarm_service_change_time{service_name="test_redis"} 1.581768125e+09

# HELP swarm_service_desired_replicas Number of replicas requested for this service
# TYPE swarm_service_desired_replicas gauge
swarm_service_desired_replicas{service_name="test_prometheus_exporter"} 1
swarm_service_desired_replicas{service_name="test_redis"} 1

# HELP swarm_service_info Information about each service
# TYPE swarm_service_info gauge
swarm_service_info{image="docker_swarm_exporter:latest",service_name="test_prometheus_exporter"} 1
swarm_service_info{image="redis:latest@sha256:7b84b346c01e5a8d204a5bb30d4521bcc3a8535bbf90c660b8595fad248eae82",service_name="test_redis"} 1

# HELP swarm_service_tasks Number of docker tasks
# TYPE swarm_service_tasks gauge
swarm_service_tasks{service_name="test_prometheus_exporter",state="running"} 1
swarm_service_tasks{service_name="test_redis",state="preparing"} 1
swarm_service_tasks{service_name="test_redis",state="running"} 0
```

## Proxying the Docker Socket

This daemon uses the docker socket to access metrics about the swarm.

By giving this daemon access to your docker socket, you are effectively giving it root access to your docker cluster.  Sadly this is just how docker works - there isn't a way to restrict permissions on the socket.

If you don't trust this daemon, you could filter its connection to docker through a proxy like the [tecnativa/docker-socket-proxy](https://github.com/Tecnativa/docker-socket-proxy).  You can configure that proxy to only allow the required access (read-only access to Service and Task APIs).  An [example docker compose file](./docker-compose-via-proxy.yml) shows this set up.

However, choosing this option means that you are now giving docker root access to the proxy daemon instead!  The proxy image is larger and more complicated (though arguably better maintained) than the 150 lines of Go code in this daemon.  Up to you.

## Breaking Changes

In December 2026 there were a couple of changes that are technically "breaking" though hopefully they are unlikely to actually break anything:

1. Scrapes now time out after 10 seconds by default rather than waiting forever.  Hopefully Docker will respond a lot faster than this!  You can adjust using the `SCRAPE_TIMEOUT` environment variable.

2. The output no longer includes the `process_*` metrics relating to the exporter process itself.  You can get the old behaviour by setting `INCLUDE_PROCESS_METRICS=true`.
