FROM scratch
COPY bin/linux/axiqra-engine /usr/local/bin/axiqra-engine
COPY bin/linux/axiqra-migrate /usr/local/bin/axiqra-migrate
EXPOSE 8080
ENTRYPOINT ["/usr/local/bin/axiqra-engine"]
CMD ["serve"]
