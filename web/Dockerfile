FROM node:22-alpine AS dependencies
WORKDIR /src
COPY signer-wasm/package.json signer-wasm/signer.d.ts signer-wasm/index.js ./signer-wasm/
COPY signer-wasm/pkg ./signer-wasm/pkg
WORKDIR /src/web
COPY web/package.json web/package-lock.json web/.npmrc ./
RUN npm ci --no-audit --no-fund
COPY web ./

FROM dependencies AS demo
EXPOSE 8080
CMD ["npm", "run", "dev", "--", "--host", "0.0.0.0", "--port", "8080", "--strictPort", "--bypass-lock"]

FROM dependencies AS build
RUN npm run build

FROM nginx:alpine AS testnet
COPY web/nginx.conf /etc/nginx/conf.d/default.conf
COPY --from=build /src/web/dist /usr/share/nginx/html
EXPOSE 8080
