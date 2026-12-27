import random
import time
from locust import FastHttpUser, task, constant_throughput

class Sensor(FastHttpUser):
    host = "http://127.0.0.1:8080"
    wait_time = constant_throughput(10)

    @task
    def send(self):
        self.client.post("/analyze", json={
            "timestamp": time.time_ns() // 1_000_000,
            "cpu": random.uniform(30, 70),
            "rps": max(0, random.gauss(500, 20)),
        })
