# Chạy từ thư mục gốc của repo:
#   docker build -f docsQ/minh-chung/mang-ao/Dockerfile -t croc-mang-ao .
FROM golang:1.27.4 AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -o /croc .

FROM debian:stable-slim
RUN apt-get update -qq && apt-get install -y -qq --no-install-recommends iproute2 iptables >/dev/null
COPY --from=build /croc /croc
COPY docsQ/minh-chung/mang-ao/mang-ao.sh /mang-ao.sh
# Trên Windows, git đổi xuống dòng thành CRLF, bash không đọc được.
RUN sed -i 's/\r$//' /mang-ao.sh
ENTRYPOINT ["bash", "/mang-ao.sh"]
