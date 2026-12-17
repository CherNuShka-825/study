#ifndef HTTP_H
#define HTTP_H

#include <stddef.h>

#define MAX_HEADER_SIZE (32 * 1024)
#define MAX_HOST_SIZE 255
#define HEADER_END "\r\n\r\n"
#define HTTP_VERSION "HTTP/1.0"

typedef struct http_request {
  char *method;
  char host[MAX_HOST_SIZE + 1];
  int port;
  char path[MAX_HEADER_SIZE + 1];
} http_request;

int parse_request_line(char *line, http_request *request);
int get_content_length(const char *headers, size_t *length);
int send_request(int remote_fd, const http_request *request,
                 const char *headers);
int send_error(int client_fd, int status, const char *reason);

#endif
