FROM scratch
COPY stream /stream
USER 65532:65532
EXPOSE 8080
ENTRYPOINT ["/stream"]
