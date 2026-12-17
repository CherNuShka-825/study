#define _GNU_SOURCE

#include <assert.h>
#include <errno.h>
#include <pthread.h>
#include <semaphore.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <unistd.h>

#include "queue.h"

static void sem_wait_checked(sem_t *sem, const char *name) {
  while (sem_wait(sem) == -1) {
    if (errno == EINTR)
      continue;

    perror(name);
    abort();
  }
}

static void sem_post_checked(sem_t *sem, const char *name) {
  if (sem_post(sem) == -1) {
    perror(name);
    abort();
  }
}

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

  if (sem_init(&q->lock, 0, 1) == -1) {
    perror("queue_init: sem_init(lock)");
    abort();
  }

  if (sem_init(&q->not_empty, 0, 0) == -1) {
    perror("queue_init: sem_init(not_empty)");
    abort();
  }

  if (sem_init(&q->not_full, 0, max_count) == -1) {
    perror("queue_init: sem_init(not_full)");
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

  if (sem_destroy(&q->not_empty) == -1) {
    perror("queue_destroy: sem_destroy(not_empty)");
    abort();
  }

  if (sem_destroy(&q->not_full) == -1) {
    perror("queue_destroy: sem_destroy(not_full)");
    abort();
  }

  if (sem_destroy(&q->lock) == -1) {
    perror("queue_destroy: sem_destroy(lock)");
    abort();
  }

  free(q);
}

int queue_add(queue_t *q, int val) {
  sem_wait_checked(&q->lock, "queue_add: sem_wait(lock)");
  q->add_attempts++;
  sem_post_checked(&q->lock, "queue_add: sem_post(lock)");

  sem_wait_checked(&q->not_full, "queue_add: sem_wait(not_full)");
  sem_wait_checked(&q->lock, "queue_add: sem_wait(lock)");

  assert(q->count <= q->max_count);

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

  sem_post_checked(&q->lock, "queue_add: sem_post(lock)");
  sem_post_checked(&q->not_empty, "queue_add: sem_post(not_empty)");

  return 1;
}

int queue_get(queue_t *q, int *val) {
  sem_wait_checked(&q->lock, "queue_get: sem_wait(lock)");
  q->get_attempts++;
  sem_post_checked(&q->lock, "queue_get: sem_post(lock)");

  sem_wait_checked(&q->not_empty, "queue_get: sem_wait(not_empty)");
  sem_wait_checked(&q->lock, "queue_get: sem_wait(lock)");

  assert(q->count >= 0);

  qnode_t *tmp = q->first;

  *val = tmp->val;
  q->first = q->first->next;

  if (q->first == NULL) {
    q->last = NULL;
  }

  free(tmp);
  q->count--;
  q->get_count++;

  sem_post_checked(&q->lock, "queue_get: sem_post(lock)");
  sem_post_checked(&q->not_full, "queue_get: sem_post(not_full)");

  return 1;
}

void queue_print_stats(queue_t *q) {
  sem_wait_checked(&q->lock, "queue_print_stats: sem_wait(lock)");

  printf("queue stats: current size %d; attempts: (%ld %ld %ld); counts (%ld "
         "%ld %ld)\n",
         q->count, q->add_attempts, q->get_attempts,
         q->add_attempts - q->get_attempts, q->add_count, q->get_count,
         q->add_count - q->get_count);

  sem_post_checked(&q->lock, "queue_print_stats: sem_post(lock)");
}
