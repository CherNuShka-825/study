#define _GNU_SOURCE
#include <assert.h>
#include <pthread.h>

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
  int err;

  queue_t *q = malloc(sizeof(queue_t));
  if (!q) {
    printf("Cannot allocate memory for a queue\n");
    abort();
  }

  q->first = NULL;
  q->last = NULL;
  q->max_count = max_count;
  q->count = 0;

  q->add_attempts = q->get_attempts = 0;
  q->add_count = q->get_count = 0;

  err = pthread_create(&q->qmonitor_tid, NULL, qmonitor, q);
  if (err) {
    printf("queue_init: pthread_create() failed: %s\n", strerror(err));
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
    fprintf(stderr, "queue_destroy: pthread_cancel failed: %s\n",
            strerror(err));
    abort();
  }
  while (q->first) {
    qnode_t *tmp = q->first;
    q->first = tmp->next;
    free(tmp);
  }
  free(q);
}

int queue_add(queue_t *q, int val) {
  q->add_attempts++;

  assert(q->count <= q->max_count);

  if (q->count == q->max_count)
    return 0;

  qnode_t *new = malloc(sizeof(qnode_t));
  if (!new) {
    printf("Cannot allocate memory for new node\n");
    abort();
  }

  new->val = val;
  new->next = NULL;

  if (!q->first) // % 4 красная ошибка появляется при записи в first
    // и последующем чтении (10->11 - старая | 12 - новая)
    q->first = q->last = new;
  else {
    // * 1 переключение потока first -> [A|NULL] <- last
    // * 3 продолжает, дальше добавляет элемент.
    q->last->next = new;
    q->last = q->last->next;
  }

  q->count++;
  // * 4 переключил поток; conunt = 2
  q->add_count++;

  return 1;
}

int queue_get(queue_t *q, int *val) {
  q->get_attempts++;

  assert(q->count >= 0);

  if (q->count == 0) // * 7 count все еще равен 1, но first = NULL
    return 0;

  qnode_t *tmp = q->first;

  *val = tmp->val; // * 10 записывает NULL; переключает контекст, писалка
                   // добавляет 998 элементов
  q->first = q->first->next; // * 9 NULL->val == SIGSEGV
  // * 2 переключение потока; first -> NULL ;[A|NULL] <- last
  // * 5 продолжает удаление

  free(tmp);
  q->count--; // * 6 count = 1
  q->get_count++;

  return 1;
}

void queue_print_stats(queue_t *q) {
  printf("queue stats: current size %d; attempts: (%ld %ld %ld); counts (%ld "
         "%ld %ld)\n",
         q->count, q->add_attempts, q->get_attempts,
         q->add_attempts - q->get_attempts, q->add_count, q->get_count,
         q->add_count - q->get_count);
}
