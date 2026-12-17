CC = gcc
CFLAGS = -pthread

BUILD = build
TARGET = $(BUILD)/proxy
OBJ = $(addprefix $(BUILD)/, main.o proxy.o http.o network.o)

.PHONY: all clean

all: $(TARGET)

$(TARGET): $(OBJ)
	$(CC) $(CFLAGS) $(OBJ) -o $(TARGET)

$(BUILD):
	mkdir -p $(BUILD)

$(BUILD)/%.o: %.c | $(BUILD)
	$(CC) $(CFLAGS) -c $< -o $@

$(BUILD)/main.o: main.c proxy.h
$(BUILD)/proxy.o: proxy.c proxy.h http.h network.h
$(BUILD)/http.o: http.c http.h network.h
$(BUILD)/network.o: network.c network.h http.h

clean:
	rm -rf $(BUILD)
