#ifndef FITOS_QUEUE_H
#define FITOS_QUEUE_H

#include <pthread.h>

typedef struct _QueueNode {
  int val;
  struct _QueueNode *next;
} qnode_t;

typedef struct _Queue {
  qnode_t *first;
  qnode_t *last;

  pthread_t qmonitor_tid;

  int count;
  int max_count;

  // queue statistics
  long add_attempts;
  long get_attempts;
  long add_count;
  long get_count;

  pthread_mutex_t lock;
  pthread_cond_t not_empty;
  pthread_cond_t not_full;
} queue_t;

queue_t *queue_init(int max_count);
void queue_destroy(queue_t *q);
int queue_add(queue_t *q, int val);
int queue_get(queue_t *q, int *val);
void queue_print_stats(queue_t *q);

#endif // FITOS_QUEUE_H
