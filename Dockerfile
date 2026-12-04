FROM golang:1.27.4 AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd ./cmd
COPY internal ./internal
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/goodsentry ./cmd/goodsentry

FROM scratch
COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/
COPY --from=build /out/goodsentry /goodsentry
COPY --from=build /go/pkg/mod/github.com/parquet-go/parquet-go@v0.33.0/LICENSE /licenses/parquet-go.txt
COPY --from=build /src/internal/portal/passworddata/LICENSE /licenses/django-common-passwords.txt
COPY --from=build /go/pkg/mod/github.com/pmezard/go-difflib@v1.0.0/LICENSE /licenses/go-difflib.txt
COPY --from=build /go/pkg/mod/github.com/go-sourcemap/sourcemap@v2.1.4+incompatible/LICENSE /licenses/go-sourcemap.txt
COPY --from=build /go/pkg/mod/github.com/google/uuid@v1.6.0/LICENSE /licenses/google-uuid.txt
USER 65532:65532
EXPOSE 8080
ENTRYPOINT ["/goodsentry"]
CMD ["serve"]
