#!/usr/bin/perl
# A docker stand-in for zeroperl's build.sh inside a rungvx sandbox.
# zeroperl-update installs it there as /usr/local/bin/docker. It runs the
# Dockerfile's instructions in the sandbox itself, so build.sh and the
# Dockerfile run unchanged. It supports the two calls build.sh makes:
#
#   docker build [--memory M] [--no-cache] --build-arg K=V ... -t TAG .
#   docker run --rm IMAGE CMD...
#
# Every stage shares the one filesystem, which holds because zeroperl's
# stages form a chain and the last one only copies /artifacts from the one
# before. The sandbox must run the Dockerfile's first base image, named in
# GVX_IMAGE.
use strict;
use warnings;

my $cmd = shift // die "docker shim: no command\n";
if ($cmd eq 'build') {
    build(@ARGV);
} elsif ($cmd eq 'run') {
    shift while @ARGV && $ARGV[0] =~ /^-/;
    shift // die "docker shim: run without an image\n";
    exec @ARGV or die "docker shim: exec $ARGV[0]: $!\n";
} else {
    die "docker shim: unsupported command '$cmd'\n";
}

sub build {
    my (%arg, $context);
    while (@_) {
        my $a = shift;
        if    ($a eq '--build-arg')           { my ($k, $v) = split /=/, shift, 2; $arg{$k} = $v }
        elsif ($a eq '--memory' || $a eq '-t') { shift }
        elsif ($a eq '--no-cache')            { }
        elsif ($a !~ /^-/)                    { $context = $a }
        else                                  { die "docker shim: unsupported build flag '$a'\n" }
    }
    defined $context or die "docker shim: build without a context\n";
    chdir $context or die "docker shim: cd $context: $!\n";
    $context = `pwd`;
    chomp $context;

    my $script = translate('Dockerfile', $context, \%arg);
    # Like docker, run the steps with the image's environment only.
    %ENV = map { $_ => $ENV{$_} } grep { exists $ENV{$_} } qw(PATH HOME);
    exec '/bin/sh', '-ec', $script or die "docker shim: exec /bin/sh: $!\n";
}

# Translates the Dockerfile into one shell script.
sub translate {
    my ($file, $context, $arg) = @_;
    open my $fh, '<', $file or die "docker shim: $file: $!\n";
    my (@sh, %stage, $line);
    my $from = 0;
    push @sh, "cd " . sq($context);
    while (my $raw = <$fh>) {
        chomp $raw;
        next if !defined $line && $raw =~ /^\s*(#|$)/;
        next if defined $line && $raw =~ /^\s*#/;    # comment inside a continuation
        $line .= $raw;
        next if $line =~ s/\\$//;
        my ($op, $rest) = $line =~ /^\s*(\w+)\s+(.*)$/ or die "docker shim: cannot parse: $line\n";
        undef $line;
        $op = uc $op;
        push @sh, "echo " . sq("--> $op $rest") . " >&2";
        if ($op eq 'FROM') {
            my ($image, $name) = $rest =~ /^(\S+)(?:\s+AS\s+(\S+))?\s*$/i
                or die "docker shim: cannot parse FROM $rest\n";
            if (!$from++ && $image ne ($ENV{GVX_IMAGE} // '')) {
                die "docker shim: the Dockerfile starts from $image, but the sandbox runs "
                  . ($ENV{GVX_IMAGE} // 'an unnamed image') . "\n";
            }
            $stage{lc $name} = 1 if defined $name;
        } elsif ($op eq 'ARG') {
            my ($k, $v) = split /=/, $rest, 2;
            if    (exists $arg->{$k}) { push @sh, "export $k=" . sq($arg->{$k}) }
            elsif (defined $v)        { push @sh, "export $k=$v" }
        } elsif ($op eq 'ENV') {
            $rest =~ /^\w+=/ or die "docker shim: only ENV KEY=VALUE is supported\n";
            push @sh, "export $rest";
        } elsif ($op eq 'WORKDIR') {
            push @sh, "mkdir -p $rest", "cd $rest";
        } elsif ($op eq 'RUN') {
            $rest !~ /^\[/ or die "docker shim: exec-form RUN is not supported\n";
            push @sh, "/bin/sh -c " . sq($rest);
        } elsif ($op eq 'COPY') {
            my @w = split ' ', $rest;
            my $src_stage;
            while (@w && $w[0] =~ /^--(\w+)=(.*)$/) {
                $1 eq 'from' or die "docker shim: unsupported COPY flag --$1\n";
                $src_stage = $2;
                shift @w;
            }
            my $dst = pop @w;
            if (defined $src_stage) {
                # All stages share one filesystem, so the files are already there.
                $stage{lc $src_stage} && "@w" eq $dst
                    or die "docker shim: unsupported COPY --from=$src_stage @w $dst\n";
                next;
            }
            push @sh, copy(sq($context), $_, $dst) for @w;
        } else {
            die "docker shim: unsupported instruction $op\n";
        }
    }
    die "docker shim: $file ends inside a continuation\n" if defined $line;
    return join "\n", @sh, '';
}

# COPY src dst: a directory's contents go into dst, a file goes into dst/ or
# becomes dst.
sub copy {
    my ($ctx, $src, $dst) = @_;
    my $s = "$ctx/" . sq($src);
    my $d = sq($dst);
    return "if [ -d $s ]; then mkdir -p $d && cp -a $s/. $d/; "
         . ($dst =~ m{/$}
            ? "else mkdir -p $d && cp -a $s $d; fi"
            : "else mkdir -p \"\$(dirname $d)\" && cp -a $s $d; fi");
}

sub sq {
    my $s = shift;
    $s =~ s/'/'\\''/g;
    return "'$s'";
}
