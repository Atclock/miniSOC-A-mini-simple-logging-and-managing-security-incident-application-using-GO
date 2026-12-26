
async function loadReport() {
    const message = document.getElementById("message");

    message.textContent = "Loading report...";

    try {
        const response = await fetch("/api/reports/summary");

        if (!response.ok) {
            throw new Error(`HTTP ${response.status}`);
        }

        const report = await response.json();

        document.getElementById("total").textContent =
            report.total_incidents;

        document.getElementById("open").textContent =
            report.by_status.open;

        document.getElementById("investigating").textContent =
            report.by_status.investigating;

        document.getElementById("resolved").textContent =
            report.by_status.resolved;

        document.getElementById("low").textContent =
            report.by_severity.Low;

        document.getElementById("medium").textContent =
            report.by_severity.Medium;

        document.getElementById("high").textContent =
            report.by_severity.High;

        document.getElementById("critical").textContent =
            report.by_severity.Critical;

        document.getElementById("unassessed").textContent =
            report.by_severity.Unassessed;

        message.textContent = "Report loaded successfully.";

    } catch (error) {
        console.error("Report loading failed:", error);
        message.textContent = "Failed to load report.";
    }
}

document.getElementById("refresh")
    .addEventListener("click", loadReport);

loadReport();

