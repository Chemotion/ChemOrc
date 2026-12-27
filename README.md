# ChemOrc

[![DOI](https://zenodo.org/badge/DOI/10.5281/zenodo.10559380.svg)](https://doi.org/10.5281/zenodo.10559380)

ChemOrc installs, runs, backs up and upgrades [Chemotion ELN](https://chemotion.net) instances,
one or several, on your own computer or server. Most people use its **web dashboard**: one
command starts it, and everything else happens in your browser. The same work can be done on
the command line too, for terminals and scripts.

![The chemOrc dashboard: an instance with its status, health, newest backups and services](https://raw.githubusercontent.com/Chemotion/chemOrc/main/docs/images/dashboard-instance.png)

## Get started

1. **Download** the program for your computer from the
   [latest release](https://github.com/Chemotion/ChemOrc/releases/latest). It is a single file:
   there is nothing to install. On macOS, Apple-silicon Macs (M1, M2, ...) take `chemOrc.arm.osx`
   and Intel Macs take `chemOrc.amd.osx`.
2. **Put it in a new, empty folder**, ideally on the drive with the most free space. Everything
   chemOrc makes (instances, backups, logs, its settings) lives there, so use the same folder every
   time. On Linux and macOS, make the file executable: `chmod u+x chemOrc` (with the file's own name).
3. **Start the dashboard** in that folder: `./chemOrc gui` (Windows: `.\chemOrc.exe gui`). Your
   browser opens on it, signed in. Follow **Getting started**, then press **Create your first
   instance**. When it is ready, press **Start**; the ELN then answers at `http://localhost:4000`.

Coming from chemCLI 0.2? Put chemOrc into your chemCLI folder and run it there: it converts the
folder. See [Migrating from chemCLI](https://github.com/Chemotion/chemOrc/blob/main/docs/start/migrating-from-chemcli.md).

The documentation is at **[chemotion.github.io/ChemOrc](https://chemotion.github.io/ChemOrc/)**: one
[page for each task](https://github.com/Chemotion/chemOrc/blob/main/docs/index.md) (installing, reverse
proxy, HTTPS, backups, upgrades and more), and the
[command reference](https://github.com/Chemotion/chemOrc/blob/main/docs/cli/README.md). What the
dashboard and the command line do, in brief:
[overview](https://github.com/Chemotion/chemOrc/blob/main/docs/start/overview.md).

## Requirements

- [Docker Engine](https://docs.docker.com/engine/install/) 28.3.3 or newer (Linux), or
  [Docker Desktop](https://docs.docker.com/desktop/) (Windows, macOS), with Docker Compose 2.24 or
  newer (the `docker compose` plugin). chemOrc checks both when it starts.
- Linux (amd64), Windows 10 or later (amd64), or macOS 13 or later (Apple silicon or Intel).

## Compatibility with Chemotion ELN

| ELN version | Notes                                                                           |
| ----------- | ------------------------------------------------------------------------------- |
| 4.0.2       | Current and recommended; new instances and `instance upgrade` use it by default |
| other 4.x   | Managed; upgrade to 4.0.2 when you can                                          |
| below 4.0   | Not managed: such an instance can only be upgraded to 4.0.2                     |

New instances are ELN 4 or newer. An instance on ELN 3 (for example one carried over from
chemCLI 0.2) can be upgraded, but there is no way back to ELN 3 through chemOrc. Scripts built on
the REST API of ELN 3 need [ChemotionApi](https://github.com/Chemotion/ChemotionApi) 40x for ELN 4.
The details are in the
[overview](https://github.com/Chemotion/chemOrc/blob/main/docs/start/overview.md#compatibility-with-chemotion-eln).

## Acknowledgments

This project has been funded by the **[DFG](https://www.dfg.de/)**.

![DFG Logo](https://raw.githubusercontent.com/Chemotion/chemOrc/main/docs/images/dfg-logo.png)

Funded by the [Deutsche Forschungsgemeinschaft (DFG, German Research Foundation)](https://www.dfg.de/) under the [National Research Data Infrastructure – NFDI4Chem](https://nfdi4chem.de/) project – Projektnummer **441958208** – since 2020.
