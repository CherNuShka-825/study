#ifndef NETWORK_H
#define NETWORK_H

#include <stddef.h>

#include "http.h"

int set_socket_timeouts(int fd);
int connect_to_server(const http_request *request);
int send_all(int fd, const void *buffer, size_t size);
int forward_request_body(int client_fd, int remote_fd, const char *body,
                         size_t received, size_t length);
int forward_response(int remote_fd, int client_fd);

#endif
