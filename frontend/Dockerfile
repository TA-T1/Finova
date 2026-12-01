# Finova frontend image: Vite build served by nginx
# Build from repo root:  docker build -f frontend/Dockerfile -t finova-frontend frontend
FROM node:22 AS build
WORKDIR /web
COPY package.json package-lock.json ./
RUN npm ci
RUN npm config set registry https://registry.npmmirror.com
RUN npm ci
COPY . .
# The browser calls the API on the host, so this is the host-visible address.
ARG VITE_API_BASE_URL=http://localhost:8080
ENV VITE_USE_MOCK=false VITE_BACKTEST_API=true VITE_API_BASE_URL=$VITE_API_BASE_URL
RUN npm run build

FROM nginx:alpine
COPY --from=build /web/dist /usr/share/nginx/html
# single-page app: unknown paths -> index.html
RUN printf 'server {\n listen 80;\n root /usr/share/nginx/html;\n location / { try_files $uri /index.html; }\n}\n' > /etc/nginx/conf.d/default.conf
EXPOSE 80
