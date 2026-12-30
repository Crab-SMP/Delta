package io.github.ezchr.delta.waterdog;

import com.google.gson.JsonObject;
import org.apache.logging.log4j.Logger;

import java.io.BufferedReader;
import java.io.IOException;
import java.io.InputStream;
import java.io.InputStreamReader;
import java.io.OutputStream;
import java.nio.charset.StandardCharsets;
import java.nio.file.AtomicMoveNotSupportedException;
import java.nio.file.Files;
import java.nio.file.Path;
import java.nio.file.StandardCopyOption;
import java.util.Arrays;
import java.util.Locale;
import java.util.concurrent.TimeUnit;
import java.util.function.Function;

/**
 * Delta's core, a program of its own (core/cmd/waterdog-plugin): taken out of the jar, started,
 * restarted when it dies, and stopped by closing its standard input, which also happens when this
 * process ends in any way.
 */
final class Core {
    /** A core that keeps dying this soon after its start is left stopped. */
    private static final long QUICK_MILLIS = 60_000;
    private static final int QUICK_DEATHS = 5;

    private final Logger logger;
    private final Path folder;
    private final Function<String, InputStream> resources;
    private Path program;
    private Path helper;
    private JsonObject settings;
    private Process process;
    private boolean stopping;
    private int quickDeaths;

    Core(Logger logger, Path folder, Function<String, InputStream> resources) {
        this.logger = logger;
        this.folder = folder;
        this.resources = resources;
    }

    /** Takes this system's binaries out of the jar, into the plugin folder's bin. */
    void extract() throws IOException {
        String os = System.getProperty("os.name").toLowerCase(Locale.ROOT);
        String arch = System.getProperty("os.arch").toLowerCase(Locale.ROOT);
        boolean windows = os.startsWith("windows");
        if (!(windows || os.startsWith("linux")) || !(arch.equals("amd64") || arch.equals("x86_64"))) {
            throw new IOException("Delta runs on Windows and Linux x86-64, not on " + os + " " + arch);
        }
        String from = "native/" + (windows ? "windows" : "linux") + "-x86_64/";
        String exe = windows ? ".exe" : "";
        Path bin = this.folder.resolve("bin");
        Files.createDirectories(bin);
        this.program = bin.resolve("delta-core" + exe).toAbsolutePath();
        if (!unpack(from + "delta-core" + exe, this.program)) {
            throw new IOException("this jar has no core for this system");
        }
        // The layout helper of drawn screens; without it the core lays them out itself.
        Path layout = bin.resolve("delta-jsonui" + exe).toAbsolutePath();
        this.helper = unpack(from + "delta-jsonui" + exe, layout) ? layout : null;
    }

    Path helper() {
        return this.helper;
    }

    /** Writes a jar entry to target unless it is there already; false when the jar has none. */
    private boolean unpack(String name, Path target) throws IOException {
        byte[] data;
        try (InputStream in = this.resources.apply(name)) {
            if (in == null) {
                return false;
            }
            data = in.readAllBytes();
        }
        if (!(Files.isRegularFile(target) && Files.size(target) == data.length && Arrays.equals(Files.readAllBytes(target), data))) {
            Path part = target.resolveSibling(target.getFileName() + ".part");
            Files.write(part, data);
            try {
                Files.move(part, target, StandardCopyOption.REPLACE_EXISTING, StandardCopyOption.ATOMIC_MOVE);
            } catch (AtomicMoveNotSupportedException e) {
                Files.move(part, target, StandardCopyOption.REPLACE_EXISTING);
            }
        }
        if (!target.toFile().setExecutable(true)) {
            this.logger.warn("could not make {} executable", target);
        }
        return true;
    }

    synchronized void start(JsonObject settings) throws IOException {
        this.settings = settings;
        launch();
    }

    private synchronized void launch() throws IOException {
        if (this.stopping) {
            return;
        }
        Process started = new ProcessBuilder(this.program.toString())
                .directory(this.folder.toFile())
                .redirectErrorStream(true)
                .start();
        this.process = started;
        OutputStream in = started.getOutputStream();
        in.write((this.settings.toString() + "\n").getBytes(StandardCharsets.UTF_8));
        in.flush(); // and stays open: its end is the core's signal to stop
        long at = System.currentTimeMillis();
        Thread reader = new Thread(() -> read(started, at), "Delta core log");
        reader.setDaemon(true);
        reader.start();
    }

    /** Forwards the core's "LEVEL<TAB>message" lines to the proxy's log until the core ends. */
    private void read(Process core, long startedAt) {
        try (BufferedReader out = new BufferedReader(new InputStreamReader(core.getInputStream(), StandardCharsets.UTF_8))) {
            for (String line = out.readLine(); line != null; line = out.readLine()) {
                log(line);
            }
        } catch (IOException e) {
            this.logger.debug("core output closed: {}", e.getMessage());
        }
        ended(core, startedAt);
    }

    private void log(String line) {
        int tab = line.indexOf('\t');
        String level = tab < 0 ? "" : line.substring(0, tab);
        String message = line.substring(tab + 1).replace("\\n", "\n");
        switch (level) {
            case "DEBUG", "INFO" -> this.logger.info(message);
            case "ERROR" -> this.logger.error(message);
            case "WARNING" -> this.logger.warn(message);
            default -> this.logger.warn(line); // not a log record: a crash's trace
        }
    }

    private synchronized void ended(Process core, long startedAt) {
        if (this.stopping || core != this.process) {
            return;
        }
        this.quickDeaths = System.currentTimeMillis() - startedAt < QUICK_MILLIS ? this.quickDeaths + 1 : 1;
        if (this.quickDeaths >= QUICK_DEATHS) {
            this.logger.error("Delta's core keeps stopping: Java players cannot join until the proxy is restarted");
            return;
        }
        this.logger.error("Delta's core stopped by itself: starting it again in 5 seconds");
        Thread again = new Thread(() -> {
            try {
                Thread.sleep(5000);
                launch();
            } catch (InterruptedException e) {
                Thread.currentThread().interrupt();
            } catch (IOException e) {
                this.logger.error("could not start Delta's core again", e);
            }
        }, "Delta core restart");
        again.setDaemon(true);
        again.start();
    }

    /** Closes the core's input, waits for it to leave, and ends it if it does not. */
    void stop() {
        Process core;
        synchronized (this) {
            this.stopping = true;
            core = this.process;
        }
        if (core == null) {
            return;
        }
        try {
            core.getOutputStream().close();
        } catch (IOException e) {
            this.logger.debug("core input: {}", e.getMessage());
        }
        try {
            if (!core.waitFor(12, TimeUnit.SECONDS)) {
                this.logger.warn("Delta's core did not stop: ending it");
                core.destroyForcibly().waitFor(5, TimeUnit.SECONDS);
            }
        } catch (InterruptedException e) {
            core.destroyForcibly();
            Thread.currentThread().interrupt();
        }
    }
}
