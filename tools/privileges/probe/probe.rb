# Service-path probe, run inside an ELN or worker container:
#   rails runner /tmp/probe.rb
# Prints one "PROBE <name> OK|FAIL <detail>" line per path. Inputs are in /tmp/probe_in/.
require 'json'
require 'tempfile'

def probe(name)
  ok, detail = yield
  puts "PROBE #{name} #{ok ? 'OK' : 'FAIL'} #{detail.to_s[0, 200].gsub(/\s+/, ' ')}"
rescue StandardError => e
  puts "PROBE #{name} FAIL exception #{e.class}: #{e.message[0, 200].gsub(/\s+/, ' ')}"
end

dir = '/tmp/probe_in'
mol = File.read("#{dir}/ethanol.mol")

probe('ketchersvc.render') do
  svg = Chemotion::SvgRenderer.ketcher_service(mol)
  [svg.to_s.include?('<svg'), "len=#{svg.to_s.size}"]
end

probe('indigo_service.render') do
  svg = IndigoService.new(mol, 'image/svg+xml').render_structure
  [svg.to_s.include?('<svg'), "len=#{svg.to_s.size}"]
end

probe('svg_renderer.chain') do
  svg = Chemotion::SvgRenderer.render_svg_from_molfile(mol)
  [svg.to_s.include?('<svg'), "len=#{svg.to_s.size}"]
end

probe('pdftext.read') do
  a = Chemotion::SdsTextService.read("#{dir}/sds.pdf")
  [a.error.nil? && a.text.to_s.include?('Hazard'), "error=#{a.error.inspect} text=#{a.text.to_s[0, 60].inspect}"]
end

probe('spectra.jcamp_zip_jcamp_n_img') do
  r = Chemotion::Jcamp::Create.spectrum("#{dir}/ir.jdx", "#{dir}/empty.mol")
  files = r.is_a?(Array) ? r.map { |x| x.respond_to?(:path) ? File.basename(x.path) : x.class.name } : r.class.name
  [r.is_a?(Array) && r.size >= 2, "result=#{files}"]
end

probe('converter.fetch_profiles') do
  r = Labimotion::Converter.fetch_profiles
  [r.is_a?(Array), "profiles=#{r.is_a?(Array) ? r.size : r.inspect}"]
end

probe('converter.create_tables') do
  r = Labimotion::Converter.create_tables(File.open("#{dir}/data.csv"))
  [r.is_a?(Hash) && r['tables'].present?, "keys=#{r.is_a?(Hash) ? r.keys : r.inspect}"]
end

probe('converter.profile_write_delete') do
  data = JSON.parse(File.read("#{dir}/profile.json"))
  data.delete('id')
  c = Labimotion::Converter.create_profile(data)
  if c.is_a?(Hash) && c['id']
    Labimotion::Converter.delete_profile(c['id'])
    left = Array(Labimotion::Converter.fetch_profiles).map { |x| x['id'] }
    [!left.include?(c['id']), "created=#{c['id']} still_listed=#{left.include?(c['id'])}"]
  else
    [false, "create returned #{c.inspect}"]
  end
end
