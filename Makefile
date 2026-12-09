.PHONY: build-ui build test clean

build-ui:
	cd web && npm install && npx tsc --noEmit && npm run build

build:
	./build.sh

test:
	go test -count=1 -v ./...

clean:
	rm -f cpa-coding.dylib cpa-coding.so cpa-coding.dll cpa-coding.h cpa-dashboard.dylib cpa-dashboard.so cpa-dashboard.dll cpa-dashboard.h
	rm -rf web/dist/
