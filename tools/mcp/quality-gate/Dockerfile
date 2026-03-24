FROM node:22-alpine
WORKDIR /app
COPY package.json package-lock.json ./
RUN npm ci --production
COPY http-server.js ./
EXPOSE 9100
CMD ["node", "http-server.js"]
