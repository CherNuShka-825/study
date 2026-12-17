#include "network.h"

#include <errno.h>
#include <netdb.h>
#include <stdio.h>
#include <sys/socket.h>
#include <sys/time.h>
#include <unistd.h>

#define PORT_STRING_SIZE 6
#define RESPONSE_BUFFER_SIZE 8192
#define BODY_BUFFER_SIZE 8192
#define RECV_TIMEOUT 30
#define SEND_TIMEOUT 30

int set_socket_timeouts(int fd) {
  struct timeval recv_timeout = {0};
  recv_timeout.tv_sec = RECV_TIMEOUT;

  if (setsockopt(fd, SOL_SOCKET, SO_RCVTIMEO, &recv_timeout,
                 sizeof(recv_timeout)) == -1) {
    perror("setsockopt SO_RCVTIMEO");
    return -1;
  }

  struct timeval send_timeout = {0};
  send_timeout.tv_sec = SEND_TIMEOUT;

  if (setsockopt(fd, SOL_SOCKET, SO_SNDTIMEO, &send_timeout,
                 sizeof(send_timeout)) == -1) {
    perror("setsockopt SO_SNDTIMEO");
    return -1;
  }

  return 0;
}

int connect_to_server(const http_request *request) {
  char port[PORT_STRING_SIZE];
  int count = snprintf(port, sizeof(port), "%d", request->port);
  if (count < 0 || (size_t)count >= sizeof(port)) {
    fprintf(stderr, "Invalid port\n");
    return -1;
  }

  struct addrinfo hints = {0};
  hints.ai_family = AF_INET;
  hints.ai_socktype = SOCK_STREAM;
  hints.ai_protocol = IPPROTO_TCP;

  struct addrinfo *result;
  int err = getaddrinfo(request->host, port, &hints, &result);
  if (err != 0) {
    fprintf(stderr, "getaddrinfo: %s\n", gai_strerror(err));
    return -1;
  }

  int remote_fd = -1;
  for (struct addrinfo *cur = result; cur != NULL; cur = cur->ai_next) {
    remote_fd = socket(cur->ai_family, cur->ai_socktype, cur->ai_protocol);
    if (remote_fd == -1) {
      perror("socket");
      continue;
    }

    if (connect(remote_fd, cur->ai_addr, cur->ai_addrlen) == 0) {
      if (set_socket_timeouts(remote_fd) == 0) {
        break;
      }

      if (close(remote_fd) == -1) {
        perror("close");
      }
      remote_fd = -1;
      continue;
    }

    perror("connect");
    if (close(remote_fd) == -1) {
      perror("close");
    }
    remote_fd = -1;
  }

  freeaddrinfo(result);

  return remote_fd;
}

int send_all(int fd, const void *buffer, size_t size) {
  const char *data = buffer;
  size_t sent = 0;

  while (sent < size) {
    ssize_t count = send(fd, data + sent, size - sent, MSG_NOSIGNAL);
    if (count == -1) {
      if (errno == EINTR) {
        continue;
      }
      perror("send");
      return -1;
    }

    if (count == 0) {
      return -1;
    }

    sent += (size_t)count;
  }

  return 0;
}

int forward_request_body(int client_fd, int remote_fd, const char *body,
                         size_t received, size_t length) {
  if (received > length) {
    received = length;
  }

  if (send_all(remote_fd, body, received) == -1) {
    return -1;
  }

  size_t remaining = length - received;
  char buffer[BODY_BUFFER_SIZE];

  while (remaining > 0) {
    size_t size = sizeof(buffer);
    if (remaining < size) {
      size = remaining;
    }

    ssize_t count = recv(client_fd, buffer, size, 0);
    if (count == -1) {
      if (errno == EINTR) {
        continue;
      }
      perror("recv");
      return -1;
    }

    if (count == 0) {
      fprintf(stderr, "Incomplete HTTP request body\n");
      return -1;
    }

    if (send_all(remote_fd, buffer, (size_t)count) == -1) {
      return -1;
    }

    remaining -= (size_t)count;
  }

  return 0;
}

int forward_response(int remote_fd, int client_fd) {
  char buffer[RESPONSE_BUFFER_SIZE];

  while (1) {
    ssize_t count = recv(remote_fd, buffer, sizeof(buffer), 0);
    if (count == -1) {
      if (errno == EINTR) {
        continue;
      }
      perror("recv");
      return -1;
    }

    if (count == 0) {
      return 0;
    }

    if (send_all(client_fd, buffer, (size_t)count) == -1) {
      return -1;
    }
  }
}
