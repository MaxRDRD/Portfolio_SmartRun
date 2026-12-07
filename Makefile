include .env
export

service-run:
	go run ./cmd/app

migrate-up:
	powershell -Command "migrate -path migrations -database ${CONN_STRING} up"

migrate-down:
	powershell -Command "migrate -path migrations -database ${CONN_STRING} down"

# -----------------------------------------------------------------------------
# Нагрузочное тестирование (Load Testing с помощью hey)
# -----------------------------------------------------------------------------

install-loadtest:
	go install github.com/rakyll/hey@latest

loadtest-health:
	hey -n 10000 -c 50 http://localhost:8080/health

loadtest-static:
	hey -n 5000 -c 50 http://localhost:8080/

loadtest-duration:
	hey -z 10s -c 50 http://localhost:8080/health

loadtest-duration-static:
	hey -z 10s -c 50 http://localhost:8080/

loadtest-stress-100:
	hey -z 10s -c 100 http://localhost:8080/health

loadtest-ratelimit:
	hey -n 50 -c 5 -m POST -H "Content-Type: application/json" -d "{\"email\":\"test@example.com\",\"password\":\"test\"}" http://localhost:8080/api/login

loadtest-all: loadtest-health loadtest-static loadtest-duration loadtest-ratelimit

proto:
	protoc --go_out=. --go_opt=paths=source_relative \
	       --go-grpc_out=. --go-grpc_opt=paths=source_relative \
	       api/proto/analytics/v1/analytics.proto