#define _GNU_SOURCE

#include <assert.h>
#include <pthread.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <unistd.h>

#include "queue.h"

void *qmonitor(void *arg) {
  queue_t *q = (queue_t *)arg;

  printf("qmonitor: [%d %d %d]\n", getpid(), getppid(), gettid());

  while (1) {
    queue_print_stats(q);
    sleep(1);
  }

  return NULL;
}

queue_t *queue_init(int max_count) {
  if (max_count <= 0) {
    fprintf(stderr, "queue_init: invalid max_count: %d\n", max_count);
    abort();
  }

  int err;

  queue_t *q = malloc(sizeof(queue_t));
  if (!q) {
    fprintf(stderr, "Cannot allocate memory for a queue\n");
    abort();
  }

  q->first = NULL;
  q->last = NULL;
  q->max_count = max_count;
  q->count = 0;

  q->add_attempts = q->get_attempts = 0;
  q->add_count = q->get_count = 0;

  err = pthread_mutex_init(&q->lock, NULL);
  if (err) {
    fprintf(stderr, "queue_init: pthread_mutex_init() failed: %s\n",
            strerror(err));
    abort();
  }

  err = pthread_cond_init(&q->not_empty, NULL);
  if (err) {
    fprintf(stderr, "queue_init: pthread_cond_init(not_empty) failed: %s\n",
            strerror(err));
    abort();
  }

  err = pthread_cond_init(&q->not_full, NULL);
  if (err) {
    fprintf(stderr, "queue_init: pthread_cond_init(not_full) failed: %s\n",
            strerror(err));
    abort();
  }

  err = pthread_create(&q->qmonitor_tid, NULL, qmonitor, q);
  if (err) {
    fprintf(stderr, "queue_init: pthread_create() failed: %s\n", strerror(err));
    abort();
  }

  return q;
}

void queue_destroy(queue_t *q) {
  if (!q) {
    return;
  }

  int err = pthread_cancel(q->qmonitor_tid);
  if (err) {
    fprintf(stderr, "queue_destroy: pthread_cancel failed: %s\n",
            strerror(err));
    abort();
  }

  err = pthread_join(q->qmonitor_tid, NULL);
  if (err) {
    fprintf(stderr, "queue_destroy: pthread_join failed: %s\n", strerror(err));
    abort();
  }

  while (q->first) {
    qnode_t *tmp = q->first;
    q->first = tmp->next;
    free(tmp);
  }

  err = pthread_cond_destroy(&q->not_empty);
  if (err) {
    fprintf(stderr,
            "queue_destroy: pthread_cond_destroy(not_empty) failed: %s\n",
            strerror(err));
    abort();
  }

  err = pthread_cond_destroy(&q->not_full);
  if (err) {
    fprintf(stderr,
            "queue_destroy: pthread_cond_destroy(not_full) failed: %s\n",
            strerror(err));
    abort();
  }

  err = pthread_mutex_destroy(&q->lock);
  if (err) {
    fprintf(stderr, "queue_destroy: pthread_mutex_destroy failed: %s\n",
            strerror(err));
    abort();
  }

  free(q);
}

int queue_add(queue_t *q, int val) {
  int err = pthread_mutex_lock(&q->lock);
  if (err) {
    fprintf(stderr, "queue_add: pthread_mutex_lock failed: %s\n",
            strerror(err));
    abort();
  }

  q->add_attempts++;

  assert(q->count <= q->max_count);

  while (q->count == q->max_count) {
    err = pthread_cond_wait(&q->not_full, &q->lock);
    if (err) {
      fprintf(stderr, "queue_add: pthread_cond_wait failed: %s\n",
              strerror(err));
      abort();
    }
  }

  qnode_t *new = malloc(sizeof(qnode_t));
  if (!new) {
    fprintf(stderr, "Cannot allocate memory for new node\n");
    abort();
  }

  new->val = val;
  new->next = NULL;

  if (!q->first)
    q->first = q->last = new;
  else {
    q->last->next = new;
    q->last = new;
  }

  q->count++;
  q->add_count++;

  err = pthread_cond_signal(&q->not_empty);
  if (err) {
    fprintf(stderr, "queue_add: pthread_cond_signal failed: %s\n",
            strerror(err));
    abort();
  }

  err = pthread_mutex_unlock(&q->lock);
  if (err) {
    fprintf(stderr, "queue_add: pthread_mutex_unlock failed: %s\n",
            strerror(err));
    abort();
  }

  return 1;
}

int queue_get(queue_t *q, int *val) {
  int err = pthread_mutex_lock(&q->lock);
  if (err) {
    fprintf(stderr, "queue_get: pthread_mutex_lock failed: %s\n",
            strerror(err));
    abort();
  }

  q->get_attempts++;

  assert(q->count >= 0);

  while (q->count == 0) {
    err = pthread_cond_wait(&q->not_empty, &q->lock);
    if (err) {
      fprintf(stderr, "queue_get: pthread_cond_wait failed: %s\n",
              strerror(err));
      abort();
    }
  }

  qnode_t *tmp = q->first;

  *val = tmp->val;
  q->first = q->first->next;

  if (q->first == NULL) {
    q->last = NULL;
  }

  free(tmp);
  q->count--;
  q->get_count++;

  err = pthread_cond_signal(&q->not_full);
  if (err) {
    fprintf(stderr, "queue_get: pthread_cond_signal failed: %s\n",
            strerror(err));
    abort();
  }

  err = pthread_mutex_unlock(&q->lock);
  if (err) {
    fprintf(stderr, "queue_get: pthread_mutex_unlock failed: %s\n",
            strerror(err));
    abort();
  }

  return 1;
}

void queue_print_stats(queue_t *q) {
  int err = pthread_mutex_lock(&q->lock);
  if (err) {
    fprintf(stderr, "queue_print_stats: pthread_mutex_lock failed: %s\n",
            strerror(err));
    abort();
  }

  printf("queue stats: current size %d; attempts: (%ld %ld %ld); counts (%ld "
         "%ld %ld)\n",
         q->count, q->add_attempts, q->get_attempts,
         q->add_attempts - q->get_attempts, q->add_count, q->get_count,
         q->add_count - q->get_count);

  err = pthread_mutex_unlock(&q->lock);
  if (err) {
    fprintf(stderr, "queue_print_stats: pthread_mutex_unlock failed: %s\n",
            strerror(err));
    abort();
  }
}
