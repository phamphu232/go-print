package main

import (
	"sync"
	"time"
)

// How long a printed job_id is refused.
const jobTTL = time.Minute

// jobKey identifies a job. The origin keeps apart two web apps that use the
// same job_id.
type jobKey struct {
	origin string
	id     int
}

// jobRegistry remembers, in memory only, the jobs that are being printed or
// were printed less than jobTTL ago.
type jobRegistry struct {
	mu   sync.Mutex
	jobs map[jobKey]time.Time // when it was printed; zero while printing
}

var printJobs = &jobRegistry{}

// start reserves the job. It returns false if it is a duplicate.
func (r *jobRegistry) start(key jobKey, now time.Time) bool {
	r.mu.Lock()
	defer r.mu.Unlock()

	for k, printed := range r.jobs {
		if !printed.IsZero() && now.Sub(printed) >= jobTTL {
			delete(r.jobs, k)
		}
	}

	if _, ok := r.jobs[key]; ok {
		return false
	}
	if r.jobs == nil {
		r.jobs = map[jobKey]time.Time{}
	}
	r.jobs[key] = time.Time{}

	return true
}

// finish keeps a printed job for jobTTL and forgets a failed one, so that it
// can be sent again.
func (r *jobRegistry) finish(key jobKey, printed bool, now time.Time) {
	r.mu.Lock()
	defer r.mu.Unlock()

	if printed {
		r.jobs[key] = now
	} else {
		delete(r.jobs, key)
	}
}
