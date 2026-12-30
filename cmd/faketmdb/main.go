// Команда faketmdb запускает поддельный TMDb для ручной проверки сайта.
package main

import (
	"cinerdle-back/internal/testutil/faketmdb"
	"flag"
	"log"
	"net/http"
	"time"
)

func main() {
	addr := flag.String("addr", "127.0.0.1:8090", "адрес для прослушивания")
	delay := flag.Duration("delay", 0, "задержка ответа о фильме")
	flag.Parse()

	fake := faketmdb.New()
	fake.Delay.Store(int64(*delay))
	log.Printf("поддельный TMDb: TMDB_BASE_URL=http://%s/3 TMDB_API_KEY=fake", *addr)
	server := &http.Server{Addr: *addr, Handler: fake, ReadHeaderTimeout: 5 * time.Second}
	log.Fatal(server.ListenAndServe())
}
