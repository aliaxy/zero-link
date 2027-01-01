import exec from "k6/execution";
import http from "k6/http";
import { Counter } from "k6/metrics";

const started = new Counter("bench_started");
const completed = new Counter("bench_completed");
const rate = Number(__ENV.BENCH_RATE);
const warmup = Number(__ENV.BENCH_WARMUP_SECONDS);
const measurement = Number(__ENV.BENCH_MEASUREMENT_SECONDS);
const duration = (seconds) => String(seconds * 1000 - 500 / rate) + "ms";
const arrival = {
	executor: "constant-arrival-rate",
	rate,
	timeUnit: "1s",
	preAllocatedVUs: 40,
	maxVUs: 100,
	gracefulStop: "5s",
};

export const options = {
	// The first tick is at t=0. Stop halfway between the last desired tick and
	// the next phase boundary so an end timer cannot race a 3001st/6001st tick.
	scenarios: {
		warmup: { ...arrival, duration: duration(warmup) },
		measurement: {
			...arrival,
			startTime: warmup + "s",
			duration: duration(measurement),
		},
	},
	maxRedirects: 0,
	discardResponseBodies: true,
};

export default function () {
	const phase = exec.scenario.name;
	started.add(1);
	const res = http.get(__ENV.BENCH_URL, {
		redirects: 0,
		timeout: "3s",
		headers: { "User-Agent": "zero-link-bench/" + phase },
		tags: { phase },
	});
	completed.add(1, {
		response: String(res.status),
		exact: String(
			res.status === 302 && res.headers.Location === __ENV.BENCH_LOCATION,
		),
	});
}
