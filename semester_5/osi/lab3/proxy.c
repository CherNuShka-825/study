#include "proxy.h"
#include "http.h"
#include "network.h"

#include <errno.h>
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/socket.h>
#include <unistd.h>

static int receive_headers(int client_fd, char *buffer, size_t *received,
                           char **header_end) {
  *received = 0;
  *header_end = NULL;

  while (*received < MAX_HEADER_SIZE) {
    ssize_t count =
        recv(client_fd, buffer + *received, MAX_HEADER_SIZE - *received, 0);
    if (count == -1) {
      if (errno == EINTR) {
        continue;
      }
      perror("recv");
      return -1;
    }

    if (count == 0) {
      fprintf(stderr, "Incomplete HTTP request\n");
      return -1;
    }

    *received += (size_t)count;
    buffer[*received] = '\0';

    *header_end = strstr(buffer, HEADER_END);
    if (*header_end != NULL) {
      return 0;
    }

    if (memchr(buffer, '\0', *received) != NULL) {
      fprintf(stderr, "Invalid HTTP header\n");
      return -1;
    }
  }

  fprintf(stderr, "HTTP header is too large\n");
  return -1;
}

static void forward_request(int client_fd, int remote_fd,
                            const http_request *request, const char *headers,
                            const char *body, size_t body_received,
                            size_t content_length) {
  if (send_request(remote_fd, request, headers) == -1) {
    fprintf(stderr, "Failed to send HTTP request\n");
    send_error(client_fd, 502, "Bad Gateway");
    return;
  }

  if (forward_request_body(client_fd, remote_fd, body, body_received,
                           content_length) == -1) {
    fprintf(stderr, "Failed to forward HTTP request body\n");
    return;
  }

  if (forward_response(remote_fd, client_fd) == -1) {
    fprintf(stderr, "Failed to forward HTTP response\n");
  }
}

static void process_request(int client_fd, char *buffer, size_t received,
                            char *header_end) {
  char *line_end = strstr(buffer, "\r\n");
  size_t line_size = (size_t)(line_end - buffer);

  char line[MAX_HEADER_SIZE + 1];
  memcpy(line, buffer, line_size);
  line[line_size] = '\0';

  const char *headers = line_end + 2;
  const char *body = header_end + sizeof(HEADER_END) - 1;
  size_t body_received = received - (size_t)(body - buffer);
  size_t content_length;

  http_request request;
  if (parse_request_line(line, &request) == -1) {
    fprintf(stderr, "Invalid HTTP request\n");
    send_error(client_fd, 400, "Bad Request");
    return;
  }

  if (get_content_length(headers, &content_length) == -1) {
    fprintf(stderr, "Invalid HTTP request body length\n");
    send_error(client_fd, 400, "Bad Request");
    return;
  }

  int remote_fd = connect_to_server(&request);
  if (remote_fd == -1) {
    fprintf(stderr, "Failed to connect to server\n");
    send_error(client_fd, 502, "Bad Gateway");
    return;
  }

  forward_request(client_fd, remote_fd, &request, headers, body, body_received,
                  content_length);

  if (close(remote_fd) == -1) {
    perror("close");
  }
}

void *handle_client(void *arg) {
  int client_fd = (int)(intptr_t)arg;
  if (set_socket_timeouts(client_fd) == -1) {
    if (close(client_fd) == -1) {
      perror("close");
    }
    return NULL;
  }

  char buffer[MAX_HEADER_SIZE + 1];
  size_t received;
  char *header_end;

  if (receive_headers(client_fd, buffer, &received, &header_end) == -1) {
    send_error(client_fd, 400, "Bad Request");
  } else {
    process_request(client_fd, buffer, received, header_end);
  }

  if (close(client_fd) == -1) {
    perror("close");
  }

  return NULL;
}
