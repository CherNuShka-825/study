#include "http.h"
#include "network.h"

#include <errno.h>
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <strings.h>

#define DEFAULT_HTTP_PORT 80
#define MAX_PORT 65535
#define HTTP_SCHEME "http://"

static int parse_url(const char *url, http_request *request) {
  if (strncmp(url, HTTP_SCHEME, sizeof(HTTP_SCHEME) - 1) != 0) {
    return -1;
  }

  const char *host = url + sizeof(HTTP_SCHEME) - 1;
  size_t host_size = strcspn(host, ":/?");
  if (host_size == 0 || host_size > MAX_HOST_SIZE) {
    return -1;
  }

  memcpy(request->host, host, host_size);
  request->host[host_size] = '\0';

  if (strspn(
          request->host,
          "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789.-") !=
      host_size) {
    return -1;
  }

  const char *path = host + host_size;
  request->port = DEFAULT_HTTP_PORT;

  if (*path == ':') {
    const char *port_start = path + 1;
    char *port_end;

    if (*port_start < '0' || *port_start > '9') {
      return -1;
    }

    errno = 0;
    long port = strtol(port_start, &port_end, 10);
    if (errno == ERANGE || port <= 0 || port > MAX_PORT) {
      return -1;
    }

    request->port = (int)port;
    path = port_end;
  }

  if (*path != '/' && *path != '?' && *path != '\0') {
    return -1;
  }

  const char *prefix = "";
  if (*path != '/') {
    prefix = "/";
  }

  int count =
      snprintf(request->path, sizeof(request->path), "%s%s", prefix, path);
  if (count < 0 || (size_t)count >= sizeof(request->path)) {
    return -1;
  }

  return 0;
}

int parse_request_line(char *line, http_request *request) {
  char *url = strchr(line, ' ');
  if (url == NULL || url == line) {
    return -1;
  }

  *url = '\0';
  url++;

  char *version = strchr(url, ' ');
  if (version == NULL || version == url) {
    return -1;
  }

  *version = '\0';
  version++;

  if (strcmp(version, HTTP_VERSION) != 0) {
    return -1;
  }

  if (strpbrk(url, "\r\n\t#") != NULL) {
    return -1;
  }

  request->method = line;

  return parse_url(url, request);
}

int get_content_length(const char *headers, size_t *length) {
  *length = 0;
  int found = 0;

  const char *cur = headers;
  while (strncmp(cur, "\r\n", 2) != 0) {
    const char *end = strstr(cur, "\r\n");
    if (end == NULL) {
      return -1;
    }

    if (strncasecmp(cur, "Transfer-Encoding:", 18) == 0) {
      return -1;
    }

    if (strncasecmp(cur, "Content-Length:", 15) == 0) {
      if (found) {
        return -1;
      }

      const char *value = cur + 15;
      while (*value == ' ' || *value == '\t') {
        value++;
      }

      if (*value < '0' || *value > '9') {
        return -1;
      }

      char *value_end;
      errno = 0;
      unsigned long long size = strtoull(value, &value_end, 10);
      if (errno == ERANGE || size > SIZE_MAX) {
        return -1;
      }

      while (*value_end == ' ' || *value_end == '\t') {
        value_end++;
      }

      if (value_end != end) {
        return -1;
      }

      *length = (size_t)size;
      found = 1;
    }

    cur = end + 2;
  }

  return 0;
}

int send_request(int remote_fd, const http_request *request,
                 const char *headers) {
  char buffer[MAX_HEADER_SIZE + MAX_HOST_SIZE + 128];

  int count = snprintf(buffer, sizeof(buffer),
                       "%s %s %s\r\n"
                       "Host: %s:%d\r\n"
                       "Connection: close\r\n",
                       request->method, request->path, HTTP_VERSION,
                       request->host, request->port);
  if (count < 0 || (size_t)count >= sizeof(buffer)) {
    fprintf(stderr, "Failed to build HTTP request\n");
    return -1;
  }

  if (send_all(remote_fd, buffer, (size_t)count) == -1) {
    return -1;
  }

  const char *cur = headers;
  while (strncmp(cur, "\r\n", 2) != 0) {
    const char *end = strstr(cur, "\r\n");
    if (end == NULL) {
      return -1;
    }

    size_t size = (size_t)(end - cur);

    if (strncasecmp(cur, "Host:", 5) != 0 &&
        strncasecmp(cur, "Connection:", 11) != 0 &&
        strncasecmp(cur, "Proxy-Connection:", 17) != 0 &&
        strncasecmp(cur, "Keep-Alive:", 11) != 0 &&
        strncasecmp(cur, "Proxy-Authorization:", 20) != 0) {
      if (send_all(remote_fd, cur, size + 2) == -1) {
        return -1;
      }
    }

    cur = end + 2;
  }

  return send_all(remote_fd, "\r\n", 2);
}

int send_error(int client_fd, int status, const char *reason) {
  char buffer[256];

  int count = snprintf(buffer, sizeof(buffer),
                       "%s %d %s\r\n"
                       "Content-Length: 0\r\n"
                       "Connection: close\r\n"
                       "\r\n",
                       HTTP_VERSION, status, reason);
  if (count < 0 || (size_t)count >= sizeof(buffer)) {
    return -1;
  }

  return send_all(client_fd, buffer, (size_t)count);
}
