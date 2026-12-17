#define _GNU_SOURCE
#include <pthread.h>
#include <stdatomic.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <unistd.h>

#define SEED 123

typedef struct Node {
  char value[100];
  struct Node *next;
  pthread_spinlock_t sync;
} Node;

typedef struct Storage {
  Node head;
} Storage;

Storage storage;
atomic_ulong iterations[3];
atomic_ulong pairs[3];
atomic_ulong swaps[3];
atomic_int stop = 0;

void check(int err, const char *name) {
  if (err) {
    fprintf(stderr, "%s: %s\n", name, strerror(err));
    abort();
  }
}

void lock_node(Node *node) {
  check(pthread_spin_lock(&node->sync), "pthread_spin_lock");
}

void unlock_node(Node *node) {
  check(pthread_spin_unlock(&node->sync), "pthread_spin_unlock");
}

void storage_init(int size) {
  unsigned int seed = SEED;
  storage.head.next = NULL;
  check(pthread_spin_init(&storage.head.sync, PTHREAD_PROCESS_PRIVATE),
        "pthread_spin_init");

  Node *last = &storage.head;
  for (int i = 0; i < size; i++) {
    Node *node = malloc(sizeof(Node));
    if (!node) {
      perror("malloc");
      abort();
    }

    int len = rand_r(&seed) % 99 + 1;
    memset(node->value, 'a', len);
    node->value[len] = '\0';
    node->next = NULL;
    check(pthread_spin_init(&node->sync, PTHREAD_PROCESS_PRIVATE),
          "pthread_spin_init");
    last->next = node;
    last = node;
  }
}

void storage_destroy(void) {
  Node *cur = storage.head.next;
  while (cur) {
    Node *next = cur->next;
    check(pthread_spin_destroy(&cur->sync), "pthread_spin_destroy");
    free(cur);
    cur = next;
  }
  storage.head.next = NULL;
  check(pthread_spin_destroy(&storage.head.sync), "pthread_spin_destroy");
}

void *reader(void *arg) {
  int id = *(int *)arg;

  while (!atomic_load(&stop)) {
    unsigned long count = 0;

    lock_node(&storage.head);
    Node *cur = storage.head.next;
    lock_node(cur);
    unlock_node(&storage.head);

    while (cur->next) {
      Node *next = cur->next;
      lock_node(next);

      size_t a = strlen(cur->value);
      size_t b = strlen(next->value);
      if ((id == 0 && a < b) || (id == 1 && a > b) || (id == 2 && a == b)) {
        count++;
      }

      unlock_node(cur);
      cur = next;
    }

    unlock_node(cur);
    atomic_store(&pairs[id], count);
    atomic_fetch_add(&iterations[id], 1);
  }
  return NULL;
}

void *swapper(void *arg) {
  int id = *(int *)arg;
  unsigned int seed = 1000 + id;

  while (!atomic_load(&stop)) {
    Node *prev = &storage.head;
    lock_node(prev);
    Node *cur = prev->next;
    lock_node(cur);

    while (cur->next) {
      Node *next = cur->next;
      lock_node(next);

      if (rand_r(&seed) % 2 == 0) {
        prev->next = next;
        cur->next = next->next;
        next->next = cur;

        unlock_node(prev);
        prev = next;
        atomic_fetch_add(&swaps[id], 1);
      } else {
        unlock_node(prev);
        prev = cur;
        cur = next;
      }
    }

    unlock_node(cur);
    unlock_node(prev);
  }
  return NULL;
}

void print_stats(void) {
  printf(
      "iterations: (%lu %lu %lu); pairs: (%lu %lu %lu); swaps: (%lu %lu %lu)\n",
      atomic_load(&iterations[0]), atomic_load(&iterations[1]),
      atomic_load(&iterations[2]), atomic_load(&pairs[0]),
      atomic_load(&pairs[1]), atomic_load(&pairs[2]), atomic_load(&swaps[0]),
      atomic_load(&swaps[1]), atomic_load(&swaps[2]));
}

int main(void) {
  int size = 100000;
  int seconds = 10;
  int ids[3] = {0, 1, 2};
  pthread_t readers[3], swappers[3];

  storage_init(size);
  for (int i = 0; i < 3; i++) {
    check(pthread_create(&readers[i], NULL, reader, &ids[i]),
          "pthread_create(reader)");
    check(pthread_create(&swappers[i], NULL, swapper, &ids[i]),
          "pthread_create(swapper)");
  }

  for (int i = 0; i < seconds; i++) {
    sleep(1);
    print_stats();
  }

  atomic_store(&stop, 1);
  for (int i = 0; i < 3; i++) {
    check(pthread_join(readers[i], NULL), "pthread_join(reader)");
    check(pthread_join(swappers[i], NULL), "pthread_join(swapper)");
  }
  storage_destroy();
  return 0;
}
