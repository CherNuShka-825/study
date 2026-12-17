#include "proxy.h"

#include <arpa/inet.h>
#include <errno.h>
#include <pthread.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/socket.h>
#include <unistd.h>

#define PROXY_PORT 80
#define LISTEN_BACKLOG 128

int main(void) {
  int server_fd = socket(AF_INET, SOCK_STREAM, 0);
  if (server_fd == -1) {
    perror("socket");
    return EXIT_FAILURE;
  }

  struct sockaddr_in address = {0};
  address.sin_family = AF_INET;
  address.sin_port = htons(PROXY_PORT);
  address.sin_addr.s_addr = htonl(INADDR_ANY);

  if (bind(server_fd, (struct sockaddr *)&address, sizeof(address)) == -1) {
    perror("bind");
    close(server_fd);
    return EXIT_FAILURE;
  }

  if (listen(server_fd, LISTEN_BACKLOG) == -1) {
    perror("listen");
    close(server_fd);
    return EXIT_FAILURE;
  }

  printf("Listening on port %d\n", PROXY_PORT);

  while (1) {
    int client_fd = accept(server_fd, NULL, NULL);
    if (client_fd == -1) {
      if (errno == EINTR || errno == ECONNABORTED) {
        continue;
      }
      perror("accept");
      break;
    }

    int *arg = malloc(sizeof(*arg));
    if (arg == NULL) {
      perror("malloc");
      if (close(client_fd) == -1) {
        perror("close");
      }
      continue;
    }

    *arg = client_fd;
    pthread_t thread;

    int err = pthread_create(&thread, NULL, handle_client, arg);
    if (err != 0) {
      fprintf(stderr, "pthread_create: %s\n", strerror(err));
      free(arg);
      if (close(client_fd) == -1) {
        perror("close");
      }
      continue;
    }

    err = pthread_detach(thread);
    if (err != 0) {
      fprintf(stderr, "pthread_detach: %s\n", strerror(err));
      break;
    }
  }

  if (close(server_fd) == -1) {
    perror("close");
  }

  return EXIT_FAILURE;
}
