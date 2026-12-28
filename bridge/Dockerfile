FROM node:22-alpine
WORKDIR /app
COPY package.json package-lock.json* ./
RUN npm install --omit=dev
COPY freshness.mjs index.mjs ./
EXPOSE 8091
CMD ["node", "index.mjs"]
